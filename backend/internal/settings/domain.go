package settings

import (
	"errors"
	"time"
)

type Settings struct {
	PrimaryCurrency string
	TimeZone        string
}

type Change struct {
	PrimaryCurrency *string
	TimeZone        *string
}

type RuleError string

func (e RuleError) Error() string { return string(e) }

const (
	ErrUnknownCurrency RuleError = "The primary currency is not one the exchange-rate provider supports."
	ErrUnknownTimeZone RuleError = "The time zone is not an IANA time zone."
)

var ErrNotFound = errors.New("settings: not found")

func Defaults() Settings {
	return Settings{PrimaryCurrency: "RSD", TimeZone: "Europe/Belgrade"}
}

func checkTimeZone(name string) error {
	// LoadLocation also takes these, and files such as "localtime" and "posix/…", but every IANA name starts with a capital.
	if name == "" || name == "Local" || name == "Factory" || name[0] > 'Z' {
		return ErrUnknownTimeZone
	}

	if _, err := time.LoadLocation(name); err != nil {
		return ErrUnknownTimeZone
	}

	return nil
}
