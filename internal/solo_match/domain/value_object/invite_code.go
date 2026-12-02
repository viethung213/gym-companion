package valueobject

import (
	"crypto/rand"
	"math/big"
	"strings"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
)

// inviteAlphabet leaves out 0, O, 1 and I so a code read aloud or retyped stays unambiguous.
const (
	inviteAlphabet   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	inviteCodeLength = 8
)

// InviteCode is the short, unguessable id in a solo invite link.
type InviteCode string

// NewInviteCode draws a random code from a cryptographic source.
func NewInviteCode() InviteCode {
	alphabetSize := big.NewInt(int64(len(inviteAlphabet)))
	var b strings.Builder
	for range inviteCodeLength {
		n, err := rand.Int(rand.Reader, alphabetSize)
		if err != nil {
			panic("crypto/rand unavailable: " + err.Error())
		}
		b.WriteByte(inviteAlphabet[n.Int64()])
	}
	return InviteCode(b.String())
}

// ParseInviteCode accepts a code as typed or pasted: surrounding spaces and lower case are fine.
func ParseInviteCode(s string) (InviteCode, error) {
	c := strings.ToUpper(strings.TrimSpace(s))
	if len(c) != inviteCodeLength {
		return "", derror.ErrInvalidInviteCode
	}
	for _, r := range c {
		if !strings.ContainsRune(inviteAlphabet, r) {
			return "", derror.ErrInvalidInviteCode
		}
	}
	return InviteCode(c), nil
}

func (c InviteCode) String() string {
	return string(c)
}
