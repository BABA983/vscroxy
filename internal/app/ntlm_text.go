package app

import (
	"errors"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

// executionErrorText is an NTLM or file-body failure in the app's language.
// Other errors keep their own text.
func executionErrorText(err error) string {
	var file *request.BodyFileError
	if errors.As(err, &file) {
		return bodyFileErrorText(file)
	}
	var failure *request.NTLMError
	if !errors.As(err, &failure) {
		return err.Error()
	}
	switch failure.Kind {
	case request.NTLMClosedConnection:
		return locales.NtlmClosedConnection()
	case request.NTLMNoChallenge:
		return locales.NtlmNoChallenge()
	case request.NTLMUsernameRequired:
		return locales.NtlmEnterUsername()
	case request.NTLMProxyRequired:
		return locales.NtlmStartProxy()
	default:
		return locales.NtlmFailureDetail(failure.Detail)
	}
}

// bodyFileErrorText names the file and the 1 GiB limit in the app's byte
// formatting. An unexpected kind keeps the request package's English text.
func bodyFileErrorText(err *request.BodyFileError) string {
	switch err.Kind {
	case request.BodyFileNotFound:
		return locales.BodyFileNotFound(err.Path)
	case request.BodyFileNotRegular:
		return locales.BodyFileNotRegular(err.Path)
	case request.BodyFileTooLarge:
		return locales.BodyFileTooLarge(err.Path, humanBytes(int(err.Size)))
	case request.BodyTooLarge:
		return locales.BodyTooLarge(humanBytes(int(err.Size)))
	case request.BodyFileUnreadable:
		return locales.BodyFileUnreadable(err.Path)
	}
	return err.Error()
}

// executionOutcome is r.Outcome() in the app's language. Only NTLM's stage has
// a message; the other outcomes keep their identifiers.
func executionOutcome(r request.Execution) string {
	var failure *request.NTLMError
	if errors.As(r.Err, &failure) {
		return locales.NtlmAuthenticationFailed()
	}
	return r.Outcome()
}
