package contract

import (
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

// Configure once before use; the validator caches struct metadata and is safe
// for concurrent validation after registration.
var contractValidator = newContractValidator()

func newContractValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		return name
	})
	for name, rule := range map[string]validator.Func{
		"notblank": func(fl validator.FieldLevel) bool {
			return strings.TrimSpace(fl.Field().String()) != ""
		},
	} {
		if err := v.RegisterValidation(name, rule); err != nil {
			panic(err) // A registration failure is a programming error.
		}
	}
	return v
}

// Validate checks the declaration's schema and field values. It does not check
// whether a cluster meets the declared requirements. Field errors use YAML names
// and include all invalid fields.
func (c *ComponentContract) Validate() error {
	if c == nil {
		return ErrNilContract
	}
	return contractValidator.Struct(c)
}
