// Adapted from DeanZFC/sub2api-custom 15bde9a07 (LGPL-3.0).
package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const apiKeyDigestPrefix = "$sha256$"

// APIKeyStoredValue is not a credential: authentication always hashes the input.
func APIKeyStoredValue(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return apiKeyDigestPrefix + hex.EncodeToString(sum[:]) + "$" + MaskAPIKey(raw)
}

func APIKeyCacheDigest(key string) string {
	if strings.HasPrefix(key, apiKeyDigestPrefix) && len(key) >= len(apiKeyDigestPrefix)+65 {
		return key[len(apiKeyDigestPrefix) : len(apiKeyDigestPrefix)+64]
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func MaskAPIKey(key string) string {
	if strings.HasPrefix(key, apiKeyDigestPrefix) && len(key) >= len(apiKeyDigestPrefix)+65 {
		return key[len(apiKeyDigestPrefix)+65:]
	}
	characters := []rune(key)
	if len(characters) <= 12 {
		return "***"
	}
	return string(characters[:6]) + "..." + string(characters[len(characters)-4:])
}

type apiKeySecretRepository interface {
	RotateSecret(context.Context, int64, int64, string, string) error
	CredentialMatches(context.Context, int64, string) (bool, error)
}

func (s *APIKeyService) AccessSecret(ctx context.Context, id, userID int64, original string) (string, error) {
	repo, ok := s.apiKeyRepo.(interface {
		AccessSecret(context.Context, int64, int64, string) (string, error)
	})
	if !ok {
		return "", infraerrors.ServiceUnavailable("API_KEY_SECRET_UNAVAILABLE", "API key retrieval is unavailable")
	}
	return repo.AccessSecret(ctx, id, userID, original)
}

func (s *APIKeyService) Regenerate(ctx context.Context, id, userID int64) (*APIKey, error) {
	key, err := s.apiKeyRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if key == nil || key.UserID != userID {
		return nil, ErrAPIKeyNotFound
	}
	repo, ok := s.apiKeyRepo.(apiKeySecretRepository)
	if !ok {
		return nil, infraerrors.ServiceUnavailable("API_KEY_ROTATION_UNAVAILABLE", "API key regeneration is unavailable")
	}
	secret, err := s.GenerateKey()
	if err != nil {
		return nil, err
	}
	old := key.Key
	if err := repo.RotateSecret(ctx, id, userID, old, secret); err != nil {
		return nil, err
	}
	s.InvalidateAuthCacheByKey(ctx, old)
	s.InvalidateAuthCacheByKey(ctx, secret)
	key.Key = secret
	return key, nil
}

// A cache snapshot may outlive a rotation or be repopulated by an in-flight
// lookup. Check the indexed credential before accepting a cached identity.
func (s *APIKeyService) validateCachedCredential(ctx context.Context, id int64, raw string) error {
	if repo, ok := s.apiKeyRepo.(apiKeySecretRepository); ok {
		if s.authLookupSlots != nil {
			select {
			case s.authLookupSlots <- struct{}{}:
				defer func() { <-s.authLookupSlots }()
			default:
				return ErrAPIKeyAuthOverloaded
			}
		}
		matches, err := repo.CredentialMatches(ctx, id, raw)
		if err != nil {
			return err
		}
		if !matches {
			return ErrAPIKeyNotFound
		}
	}
	return nil
}

// 未轮换的历史明文与摘要共存；列表统一使用 MaskAPIKey。
func IsStoredDigest(key string) bool { return strings.HasPrefix(key, apiKeyDigestPrefix) }

func DisplayAPIKey(key string) string {
	if IsStoredDigest(key) {
		return MaskAPIKey(key)
	}
	return key
}

// 本进程的裁判通过回环地址调用网关。短效凭据绑定数据库中的当前摘要，轮换后自动失效。
var judgeSigningKey = []byte(rand.Text())

const judgePrefix = "$judge$"

func judgeMAC(key *APIKey, payload string) string {
	mac := hmac.New(sha256.New, judgeSigningKey)
	mac.Write([]byte(payload + ":" + key.Key))
	return hex.EncodeToString(mac.Sum(nil))
}
func judgeCredential(key *APIKey) string {
	if !IsStoredDigest(key.Key) {
		return key.Key
	}
	payload := strconv.FormatInt(key.ID, 10) + ":" + strconv.FormatInt(time.Now().Add(2*time.Minute).Unix(), 10)
	return judgePrefix + payload + ":" + judgeMAC(key, payload)
}
func (s *APIKeyService) verifyJudgeCredential(ctx context.Context, raw string) (*APIKey, error) {
	payload, sig, ok := strings.Cut(strings.TrimPrefix(raw, judgePrefix), ":")
	if !ok {
		return nil, ErrAPIKeyNotFound
	}
	id, err := strconv.ParseInt(payload, 10, 64)
	expires, sig, ok := strings.Cut(sig, ":")
	expiry, parseErr := strconv.ParseInt(expires, 10, 64)
	if err != nil || !ok || parseErr != nil || expiry <= time.Now().Unix() {
		return nil, ErrAPIKeyNotFound
	}
	key, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal([]byte(sig), []byte(judgeMAC(key, payload+":"+expires))) {
		return nil, ErrAPIKeyNotFound
	}
	return key, nil
}
