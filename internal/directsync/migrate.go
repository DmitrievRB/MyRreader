package directsync

import (
	"errors"
	"os"
	"strings"

	"MyRreader/internal/sync/secrets"
)

// MigrateLegacySecrets performs a one-time migration of direct_tls_key and direct_clients
// from a profile-local secrets store (typically data/profiles/default/sync_secrets.dpapi)
// into the shared directsync secrets store (data/shared/directsync_secrets.dpapi).
// Existing entries in sharedStore are preserved and never overwritten.
func MigrateLegacySecrets(sharedStore, legacyStore *secrets.Store) error {
	if sharedStore == nil || legacyStore == nil {
		return nil
	}
	if sharedStore.Path() != "" && sharedStore.Path() == legacyStore.Path() {
		return nil
	}
	if legacyStore.Path() != "" {
		if _, err := os.Stat(legacyStore.Path()); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
	}

	if err := migrateTLSKey(sharedStore, legacyStore); err != nil {
		return err
	}
	return migratePairedClients(sharedStore, legacyStore)
}

func migrateTLSKey(sharedStore, legacyStore *secrets.Store) error {
	hasShared, err := sharedStore.Has(tlsKeySecretID)
	if err != nil {
		return err
	}

	var keyRec storedTLSKey
	ok, err := legacyStore.Get(tlsKeySecretID, &keyRec)
	if err != nil || !ok {
		return nil
	}
	if !hasShared && strings.TrimSpace(keyRec.KeyPEM) != "" {
		if err := sharedStore.Set(tlsKeySecretID, keyRec); err != nil {
			return err
		}
	}
	_ = legacyStore.Delete(tlsKeySecretID)
	return nil
}

func migratePairedClients(sharedStore, legacyStore *secrets.Store) error {
	var legacyClients map[string]PairedClient
	ok, err := legacyStore.Get(pairedClientsSecretID, &legacyClients)
	if err != nil || !ok || len(legacyClients) == 0 {
		return nil
	}

	for id, c := range legacyClients {
		c.ProfileID = normalizeProfileID(c.ProfileID)
		legacyClients[id] = c
	}

	var sharedClients map[string]PairedClient
	hasShared, err := sharedStore.Get(pairedClientsSecretID, &sharedClients)
	if err != nil {
		return err
	}

	if !hasShared || len(sharedClients) == 0 {
		if err := sharedStore.Set(pairedClientsSecretID, legacyClients); err != nil {
			return err
		}
	} else {
		changed := false
		for id, c := range legacyClients {
			if _, exists := sharedClients[id]; !exists {
				sharedClients[id] = c
				changed = true
			}
		}
		if changed {
			if err := sharedStore.Set(pairedClientsSecretID, sharedClients); err != nil {
				return err
			}
		}
	}

	_ = legacyStore.Delete(pairedClientsSecretID)
	return nil
}
