package exitcode

import (
	"slices"

	"github.com/Decodo/pobear/pkg/fault"
)

const (
	Success        = 0
	AuthFailure    = 1
	UsageError     = 3
	PartialFailure = 4
	Fatal          = 5
)

const signalBase = 128

func FromSignal(number int) int { return signalBase + number }

func Interrupted(code int) bool { return code > signalBase }

func FromValidationFault(k fault.Kind) int {
	if k == fault.Auth {
		return AuthFailure
	}
	return UsageError
}

func FromRun(succeeded, failed int, kinds []fault.Kind) int {
	if failed == 0 {
		return Success
	}
	if slices.Contains(kinds, fault.ProviderCap) {
		return UsageError
	}
	if succeeded > 0 {
		return PartialFailure
	}
	if len(kinds) != failed {
		return Fatal
	}
	for _, k := range kinds {
		if k != fault.Auth {
			return Fatal
		}
	}
	return AuthFailure
}
