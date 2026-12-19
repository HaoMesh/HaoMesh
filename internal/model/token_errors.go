package model

import "errors"

// ErrTokenNotRecoverable marks legacy API tokens that were created before
// sealed plaintext storage existed; the owner must rotate them to get a
// revealable token.
var ErrTokenNotRecoverable = errors.New("api token was created before recoverable storage; rotate it to obtain a new token")
