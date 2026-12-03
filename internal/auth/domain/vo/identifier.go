package vo

import "strings"

type IdentifierKind string

const (
	IdentifierEmail IdentifierKind = "email"
	IdentifierPhone IdentifierKind = "phone"
)

type Identifier struct {
	kind  IdentifierKind
	value string
}

// ClassifyIdentifier also supports legacy OTP events that did not store their kind.
func ClassifyIdentifier(raw string) IdentifierKind {
	if strings.Contains(raw, "@") {
		return IdentifierEmail
	}
	return IdentifierPhone
}

func NewIdentifier(raw string) (Identifier, error) {
	kind := ClassifyIdentifier(raw)
	if kind == IdentifierEmail {
		email, err := NewEmail(raw)
		if err != nil {
			return Identifier{}, err
		}
		return Identifier{kind: kind, value: email.Value()}, nil
	}
	phone, err := NewPhone(raw)
	if err != nil {
		return Identifier{}, err
	}
	return Identifier{kind: kind, value: phone.Value()}, nil
}

func (i Identifier) Kind() IdentifierKind { return i.kind }
func (i Identifier) Value() string        { return i.value }
