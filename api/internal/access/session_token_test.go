package access

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHashSessionToken(t *testing.T) {
	// sha256("abc")
	assert.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", HashSessionToken("abc"))
	assert.NotEqual(t, HashSessionToken("a"), HashSessionToken("b"))
}
