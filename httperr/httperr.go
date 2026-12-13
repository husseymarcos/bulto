// Package httperr builds the field-level validation errors handlers
// return for business rules the form validators cannot express.
package httperr

import (
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// Invalid returns a 422 input error carrying one message for one field.
func Invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
