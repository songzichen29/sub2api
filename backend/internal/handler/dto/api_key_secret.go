// Adapted from DeanZFC/sub2api-custom 15bde9a07 (LGPL-3.0).
package dto

// APIKeySecret is used only by successful create/rotation responses. The embedded
// APIKey keeps a mask, so idempotency storage never receives the credential.
type APIKeySecret struct {
	APIKey
	Key             string `json:"key"`
	SecretAvailable bool   `json:"secret_available"`
}

func (k *APIKeySecret) IdempotencyStoredResponse() interface{} { return k.APIKey }
