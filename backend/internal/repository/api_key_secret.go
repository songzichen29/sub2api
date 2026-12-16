// Adapted from DeanZFC/sub2api-custom 15bde9a07 (LGPL-3.0).
package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func ProvideAPIKeyRepository(client *dbent.Client, db *sql.DB, encryptor service.SecretEncryptor, cfg *config.Config) service.APIKeyRepository {
	repo := &apiKeyRepository{client: client, sql: db}
	if cfg.Totp.EncryptionKeyConfigured {
		repo.encryptor = encryptor
	}
	return repo
}

const apiKeyCipherDomain = "sub2api:api-key:v1:"

func (r *apiKeyRepository) ciphertextForWrite(raw string) (*string, error) {
	if r.digestOnly {
		return nil, nil
	}
	ciphertext, err := r.encryptSecret(raw)
	return &ciphertext, err
}

func (r *apiKeyRepository) encryptSecret(raw string) (string, error) {
	if r.encryptor == nil {
		return "", infraerrors.ServiceUnavailable("API_KEY_ENCRYPTION_UNAVAILABLE", "A fixed encryption key is required to store API keys")
	}
	return r.encryptor.Encrypt(apiKeyCipherDomain + raw)
}

// 只在所有者主动操作时读取密文。补录旧摘要必须证明原文匹配，不能覆盖已轮换的值。
func (r *apiKeyRepository) AccessSecret(ctx context.Context, id, userID int64, original string) (string, error) {
	record, err := r.activeQuery().Where(apikey.IDEQ(id), apikey.UserIDEQ(userID)).
		Select(apikey.FieldKey, apikey.FieldSecretCiphertext).Only(ctx)
	if dbent.IsNotFound(err) {
		return "", service.ErrAPIKeyNotFound
	}
	if err != nil {
		return "", err
	}
	if !service.IsStoredDigest(record.Key) {
		return record.Key, nil
	}
	if record.SecretCiphertext != nil {
		return r.decryptSecret(record.Key, *record.SecretCiphertext)
	}
	if original == "" {
		return "", infraerrors.Conflict("API_KEY_ORIGINAL_REQUIRED", "Provide the original API key to restore copying")
	}
	if service.APIKeyStoredValue(original) != record.Key {
		return "", infraerrors.BadRequest("API_KEY_ORIGINAL_MISMATCH", "The original API key does not match")
	}
	ciphertext, err := r.encryptSecret(original)
	if err != nil {
		return "", err
	}
	updated, err := r.client.APIKey.Update().
		Where(apikey.IDEQ(id), apikey.UserIDEQ(userID), apikey.KeyEQ(record.Key), apikey.DeletedAtIsNil(), apikey.SecretCiphertextIsNil()).
		SetSecretCiphertext(ciphertext).Save(ctx)
	if err != nil {
		return "", err
	}
	if updated != 1 {
		return "", infraerrors.Conflict("API_KEY_CHANGED", "API key changed; refresh and retry")
	}
	return original, nil
}

func (r *apiKeyRepository) decryptSecret(stored, ciphertext string) (string, error) {
	if r.encryptor == nil {
		return "", infraerrors.ServiceUnavailable("API_KEY_ENCRYPTION_UNAVAILABLE", "A fixed encryption key is required to retrieve API keys")
	}
	plaintext, err := r.encryptor.Decrypt(ciphertext)
	raw, ok := strings.CutPrefix(plaintext, apiKeyCipherDomain)
	if err != nil || !ok || service.APIKeyStoredValue(raw) != stored {
		return "", errors.New("could not verify encrypted API key")
	}
	return raw, nil
}

func (r *apiKeyRepository) RotateSecret(ctx context.Context, id, userID int64, previous, raw string) error {
	ciphertext, err := r.ciphertextForWrite(raw)
	if err != nil {
		return err
	}
	update := r.client.APIKey.Update().
		Where(apikey.IDEQ(id), apikey.UserIDEQ(userID), apikey.KeyEQ(previous), apikey.DeletedAtIsNil()).
		SetKey(service.APIKeyStoredValue(raw)).SetUpdatedAt(time.Now())
	if ciphertext == nil {
		update.ClearSecretCiphertext()
	}
	n, err := update.SetNillableSecretCiphertext(ciphertext).Save(ctx)
	if err != nil {
		return translatePersistenceError(err, nil, service.ErrAPIKeyExists)
	}
	if n != 1 {
		return infraerrors.Conflict("API_KEY_CHANGED", "API key changed; refresh before regenerating")
	}
	return nil
}

func (r *apiKeyRepository) CredentialMatches(ctx context.Context, id int64, raw string) (bool, error) {
	return r.activeQuery().Where(apikey.IDEQ(id), apikey.KeyIn(service.APIKeyStoredValue(raw), raw)).Exist(ctx)
}
