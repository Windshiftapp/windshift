// Package ldap provides LDAP directory integration for user synchronization.
package ldap

import (
	"errors"

	"windshift/internal/models"
)

type Client interface {
	Close()
	TestConnection() error
	SearchUsers() ([]LDAPUser, error)
}

func NewClient(*models.LDAPConfig, string) (Client, error) {
	return nil, errors.New("LDAP is unavailable on Workers")
}
