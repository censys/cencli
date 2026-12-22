package cenclierrors

import (
	"context"
	"errors"
	"strings"
)

type CencliError interface {
	// Title is the canonical identifier for the error.
	// Must be short and concise, and not depend on context.
	// Should not produce styled output.
	Title() string
	// Error is the underlying error detail.
	// Should not produce styled output.
	Error() string
	// ShouldPrintUsage indicates whether the error should print usage
	// information for the offending command when this error occurs.
	ShouldPrintUsage() bool
}

var _ error = CencliError(nil)

type cencliError struct {
	err error
}

func NewCencliError(err error) CencliError {
	if err == nil {
		return nil
	}
	// If already a CencliError, return it directly to avoid double-wrapping
	var ce CencliError
	if errors.As(err, &ce) {
		return ce
	}
	return &cencliError{err: err}
}

func (e *cencliError) Error() string {
	return e.err.Error()
}

func (e *cencliError) Unwrap() error {
	return e.err
}

func (e *cencliError) Title() string {
	return "Error"
}

func (e *cencliError) ShouldPrintUsage() bool {
	return false
}

type PartialError interface {
	CencliError
}

type partialError struct {
	err CencliError
}

// ToPartialError wraps a CencliError in a PartialError.
// If err is nil, it returns nil.
func ToPartialError(err CencliError) PartialError {
	if err == nil {
		return nil
	}
	return &partialError{err: err}
}

func (e *partialError) Error() string {
	var sb strings.Builder
	sb.WriteString(e.err.Error())
	sb.WriteString("\n\nsome data was successfully retrieved before this error occurred")
	return sb.String()
}

func (e *partialError) Title() string {
	return e.err.Title() + " (partial data)"
}

func (e *partialError) ShouldPrintUsage() bool {
	return e.err.ShouldPrintUsage()
}

func (e *partialError) Unwrap() error {
	return e.err
}

// NewUsageError creates a CencliError for command usage errors.
// This should be used for errors like invalid flags, missing arguments, etc.
// These errors will trigger usage information to be printed.
func NewUsageError(err error) CencliError {
	if err == nil {
		return nil
	}
	return &usageError{err: err}
}

type usageError struct {
	err error
}

func (e *usageError) Error() string {
	return e.err.Error()
}

func (e *usageError) Title() string {
	return "Usage Error"
}

func (e *usageError) ShouldPrintUsage() bool {
	return true
}

func (e *usageError) Unwrap() error {
	return e.err
}

// NewInterruptedError creates a CencliError for interrupted operations.
// This should used exclusively for context.Canceled errors.
func NewInterruptedError() CencliError {
	return &interruptedError{}
}

type interruptedError struct{}

func (e *interruptedError) Error() string {
	return "the operation was interrupted before it completed"
}

func (e *interruptedError) Title() string {
	return "Interrupted"
}

func (e *interruptedError) ShouldPrintUsage() bool {
	return false
}

func (e *interruptedError) Unwrap() error {
	return context.Canceled
}

// NewDeadlineExceededError creates a CencliError for deadline exceeded errors.
// This should used exclusively for context.DeadlineExceeded errors.
func NewDeadlineExceededError() CencliError {
	return &deadlineExceededError{}
}

type deadlineExceededError struct{}

func (e *deadlineExceededError) Error() string {
	return "the operation timed out before it could be completed"
}

func (e *deadlineExceededError) Title() string {
	return "Timeout"
}

func (e *deadlineExceededError) ShouldPrintUsage() bool {
	return false
}

func (e *deadlineExceededError) Unwrap() error {
	return context.DeadlineExceeded
}

// ParseContextError parses a context error into a CencliError.
// This should only be called on errors returned from ctx.Err().
func ParseContextError(err error) CencliError {
	switch {
	case errors.Is(err, context.Canceled):
		return NewInterruptedError()
	case errors.Is(err, context.DeadlineExceeded):
		return NewDeadlineExceededError()
	default:
		return NewCencliError(err)
	}
}

type unwrappableCencliError interface {
	CencliError
	Unwrap() error
}

// IsDeadlineExceeded checks if an error is due to a deadline exceeded error.
func IsDeadlineExceeded(err error) bool {
	if err == nil {
		return false
	}

	var domainError unwrappableCencliError
	if errors.As(err, &domainError) {
		return errors.Is(domainError.Unwrap(), context.DeadlineExceeded)
	}
	return errors.Is(err, context.DeadlineExceeded)
}

// IsInterrupted checks if an error is due to interruption (signal or context cancellation).
func IsInterrupted(err error) bool {
	if err == nil {
		return false
	}
	var domainError unwrappableCencliError
	if errors.As(err, &domainError) {
		return errors.Is(domainError.Unwrap(), context.Canceled)
	}
	return errors.Is(err, context.Canceled)
}

type noOrgIDError struct{}

func (e *noOrgIDError) Error() string {
	return "no organization ID available. Pass --org-id, or run 'censys auth set-org <id>' to store a default for this profile"
}

func (e *noOrgIDError) Title() string {
	return "No Organization ID"
}

func (e *noOrgIDError) ShouldPrintUsage() bool {
	return true
}

func NewNoOrgIDError() CencliError {
	return &noOrgIDError{}
}

type organizationRequiredError struct {
	cmdPath string
	binding string
}

func (e *organizationRequiredError) Error() string {
	return e.cmdPath + " needs an organization. " + e.binding + " " +
		"To use an organization, run 'censys auth login --profile <name>' and choose one, or use a personal access token."
}

func (e *organizationRequiredError) Title() string { return "Organization Required" }

func (e *organizationRequiredError) ShouldPrintUsage() bool { return false }

// NewOrganizationRequiredError is returned when a command that needs an
// organization runs with a credential bound to the user's free account. cmdPath
// is the invoked command (e.g. "censys enrich") and binding is a sentence that
// says what the credential is bound to.
func NewOrganizationRequiredError(cmdPath, binding string) CencliError {
	return &organizationRequiredError{cmdPath: cmdPath, binding: binding}
}

type freeAccountRequiredError struct {
	cmdPath     string
	binding     string
	alternative string
}

func (e *freeAccountRequiredError) Error() string {
	msg := e.cmdPath + " works only with your free account. " + e.binding + " "
	if e.alternative != "" {
		msg += e.alternative + " "
	}
	return msg + "To use your free account, run 'censys auth login --profile <name>' and choose it, or use a personal access token."
}

func (e *freeAccountRequiredError) Title() string { return "Free Account Required" }

func (e *freeAccountRequiredError) ShouldPrintUsage() bool { return false }

// NewFreeAccountRequiredError is returned when a free-account-only command runs
// with a credential bound to an organization. cmdPath is the invoked command,
// binding is a sentence that says what the credential is bound to, and
// alternative is an optional sentence that points at the organization's
// equivalent command.
func NewFreeAccountRequiredError(cmdPath, binding, alternative string) CencliError {
	return &freeAccountRequiredError{cmdPath: cmdPath, binding: binding, alternative: alternative}
}

type orgIDNotApplicableError struct{ binding string }

func (e *orgIDNotApplicableError) Error() string {
	return "--org-id and --no-org apply only to personal access tokens. " + e.binding + " " +
		"To use another organization, run 'censys auth login --profile <name>' and choose it, or use a personal access token."
}

func (e *orgIDNotApplicableError) Title() string {
	return "Organization ID Not Applicable"
}

func (e *orgIDNotApplicableError) ShouldPrintUsage() bool {
	return true
}

// NewOrgIDNotApplicableError is returned when --org-id or --no-org is passed
// with a credential bound to one organization or the free account. binding is
// a sentence that says what the credential is bound to.
func NewOrgIDNotApplicableError(binding string) CencliError {
	return &orgIDNotApplicableError{binding: binding}
}

type commandMovedError struct{ detail string }

func (e *commandMovedError) Error() string { return e.detail }

func (e *commandMovedError) Title() string { return "Command Moved" }

func (e *commandMovedError) ShouldPrintUsage() bool { return false }

// NewCommandMovedError is returned by a removed command. detail names the
// commands that replace it.
func NewCommandMovedError(detail string) CencliError {
	return &commandMovedError{detail: detail}
}
