package email

import "errors"

// Client is the connection a provider would need to poll a mailbox.
type Client interface {
	IMAPClient
	AuthenticateBasic(username, password string) error
	AuthenticateXOAuth2(email, accessToken string) error
}

func Connect(ConnectOptions) (Client, error) {
	return nil, errors.New("IMAP is unavailable on Workers, use Email Routing for inbound messages")
}
