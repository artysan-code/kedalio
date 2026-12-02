package instance

import (
	"fmt"
	"strings"

	"kedalio/core/vault"
)

// minEmbedKey is the shortest key accepted: the mask hides the key wherever it stands, and a short one would blank
// ordinary text and refuse most writes. The error never says the key or its length.
const minEmbedKey = 8

func checkEmbedKey(key string) error {
	if key != "" && len(key) < minEmbedKey {
		return fmt.Errorf("KEDALIO_EMBED_API_KEY is too short to be a key (at least %d characters)", minEmbedKey)
	}
	return nil
}

// maskWith adds one more value to hide to a mask: the key of the embeddings server, which lives in the environment and
// which no page may carry. An empty key leaves the mask as it is.
func maskWith(mask func(string) string, key string) func(string) string {
	if key == "" {
		return mask
	}
	return func(s string) string { return mask(strings.ReplaceAll(s, key, vault.Hidden)) }
}
