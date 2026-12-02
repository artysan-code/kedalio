package instance

import (
	"strings"

	"kedalio/core/vault"
)

// maskWith adds one more value to hide to a mask: the key of the embeddings server, which lives in the environment and
// which no page may carry. An empty key leaves the mask as it is.
func maskWith(mask func(string) string, key string) func(string) string {
	if key == "" {
		return mask
	}
	return func(s string) string { return mask(strings.ReplaceAll(s, key, vault.Hidden)) }
}
