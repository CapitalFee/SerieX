package withholding

import "fmt"

// maxAmount is the largest amount accepted anywhere ($100 million), so that
// no arithmetic can overflow.
const maxAmount = 100_000_000_00

const frequencyMessage = "Choose how often the pay comes: every week, every 2 weeks, twice a month or every month."

// InputError is a problem with an input, in plain words, with the JSON path of
// the field (for example "ytdRetirement" or "changes.0.amount").
type InputError struct {
	Field   string
	Message string
}

func (e *InputError) Error() string { return e.Message }

// ValidationField returns the field path, the way the server's validator
// errors carry it.
func (e *InputError) ValidationField() string { return e.Field }

func inputErr(field, format string, args ...any) error {
	return &InputError{Field: field, Message: fmt.Sprintf(format, args...)}
}
