package auth

import (
	"errors"

	"github.com/zalando/go-keyring"
)

// The tokens of the accounts the user can switch to are kept in the Windows
// Credential Manager too, one each, under the account's user ID.
var accountsService = "linkcord-accounts"

// SaveAccount keeps token as the account id's, to switch to it later.
func SaveAccount(id, token string) error {
	return keyring.Set(accountsService, id, token)
}

// LoadAccount returns the token kept for the account id.
func LoadAccount(id string) (string, error) {
	return keyring.Get(accountsService, id)
}

// DeleteAccount forgets the token kept for the account id.
func DeleteAccount(id string) error {
	err := keyring.Delete(accountsService, id)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
