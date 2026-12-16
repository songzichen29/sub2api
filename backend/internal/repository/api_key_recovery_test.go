package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyEncryptedLifecycle(t *testing.T) {
	ctx := context.Background()
	r, client := newAPIKeyRepoSQLite(t)
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "owner@example.org")
	key := &service.APIKey{UserID: user.ID, Name: "dev", Key: "sk-local-encryption-example", Status: service.StatusActive}
	require.NoError(t, r.Create(ctx, key))
	record, err := client.APIKey.Get(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, service.APIKeyStoredValue(key.Key), record.Key)
	require.NotNil(t, record.SecretCiphertext)
	require.NotContains(t, *record.SecretCiphertext, key.Key)
	_, err = r.GetByKeyForAuth(ctx, record.Key)
	require.ErrorIs(t, err, service.ErrAPIKeyNotFound)
	for range 2 {
		raw, err := r.AccessSecret(ctx, key.ID, user.ID, "")
		require.NoError(t, err)
		require.Equal(t, key.Key, raw)
	}
	_, err = r.AccessSecret(ctx, key.ID, user.ID+1, "")
	require.ErrorIs(t, err, service.ErrAPIKeyNotFound)
	_, err = r.decryptSecret(service.APIKeyStoredValue("different"), *record.SecretCiphertext)
	require.Error(t, err)
	_, err = r.decryptSecret(record.Key, "damaged")
	require.Error(t, err)
	const rotated = "sk-local-rotated-example"
	require.NoError(t, r.RotateSecret(ctx, key.ID, user.ID, record.Key, rotated))
	raw, err := r.AccessSecret(ctx, key.ID, user.ID, "")
	require.NoError(t, err)
	require.Equal(t, rotated, raw)
	ok, err := r.CredentialMatches(ctx, key.ID, key.Key)
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, r.Delete(ctx, key.ID))
	_, err = r.AccessSecret(ctx, key.ID, user.ID, "")
	require.ErrorIs(t, err, service.ErrAPIKeyNotFound)
}

func TestAPIKeyHistoricalSecretRecovery(t *testing.T) {
	ctx := context.Background()
	r, client := newAPIKeyRepoSQLite(t)
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "history@example.org")
	for _, raw := range []string{"sk-old-plaintext-example", "sk-historical-digest-example"} {
		stored := raw
		if raw == "sk-historical-digest-example" {
			stored = service.APIKeyStoredValue(raw)
		}
		key, err := client.APIKey.Create().SetUserID(user.ID).SetKey(stored).SetName("old").SetQuotaUsed(3).Save(ctx)
		require.NoError(t, err)
		authenticated, err := r.GetByKeyForAuth(ctx, raw)
		require.NoError(t, err)
		require.Equal(t, key.ID, authenticated.ID)
		if stored != raw {
			_, err = r.AccessSecret(ctx, key.ID, user.ID, "")
			require.ErrorContains(t, err, "API_KEY_ORIGINAL_REQUIRED")
			_, err = r.AccessSecret(ctx, key.ID, user.ID, "sk-not-this-key")
			require.ErrorContains(t, err, "API_KEY_ORIGINAL_MISMATCH")
			_, err = r.AccessSecret(ctx, key.ID, user.ID+1, raw)
			require.ErrorIs(t, err, service.ErrAPIKeyNotFound)
			_, err = r.AccessSecret(ctx, key.ID, user.ID, raw)
			require.NoError(t, err)
		}
		value, err := r.AccessSecret(ctx, key.ID, user.ID, "")
		require.NoError(t, err)
		require.Equal(t, raw, value)
		current, err := client.APIKey.Get(ctx, key.ID)
		require.NoError(t, err)
		require.Equal(t, stored, current.Key)
		require.Equal(t, 3.0, current.QuotaUsed)
		ok, err := r.CredentialMatches(ctx, key.ID, raw)
		require.NoError(t, err)
		require.True(t, ok)
	}
}

func TestAPIKeyEncryptionRequiresPersistentConfiguration(t *testing.T) {
	ctx := context.Background()
	r, client := newAPIKeyRepoSQLite(t)
	owner := mustCreateAPIKeyRepoUser(t, ctx, client, "configured@example.org")
	key := &service.APIKey{UserID: owner.ID, Name: "example", Key: "sk-local-configuration-test", Status: service.StatusActive}
	cfg := &config.Config{}
	provider := ProvideAPIKeyRepository(client, nil, r.encryptor, cfg)
	require.ErrorContains(t, provider.Create(ctx, key), "API_KEY_ENCRYPTION_UNAVAILABLE")
	require.Zero(t, client.APIKey.Query().CountX(ctx))
	cfg.Totp.EncryptionKeyConfigured = true
	provider = ProvideAPIKeyRepository(client, nil, r.encryptor, cfg)
	require.NoError(t, provider.Create(ctx, key))
	require.NotNil(t, client.APIKey.GetX(ctx, key.ID).SecretCiphertext)
}
