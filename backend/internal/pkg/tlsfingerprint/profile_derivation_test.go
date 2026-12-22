package tlsfingerprint

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProfileForAccountIsDeterministicAndDistinct(t *testing.T) {
	base := &Profile{Name: "built-in"}
	first := base.ForAccount(100)
	firstAgain := base.ForAccount(100)
	other := base.ForAccount(101)

	require.NotNil(t, first)
	require.Equal(t, first.CacheKey(), firstAgain.CacheKey(), "same account/profile must be stable")
	require.NotEqual(t, first.CacheKey(), other.CacheKey(), "different accounts should receive different derived variants")
	require.Equal(t, uint16(0x1301), first.CipherSuites[0], "keep the compatible TLS 1.3 prefix")
	require.Equal(t, uint16(0x001d), first.Curves[0], "keep X25519 as the preferred group")
	require.Equal(t, uint16(0x0403), first.SignatureAlgorithms[0], "keep the compatible signature prefix")
	// The source profile is not mutated while deriving account variants.
	require.Empty(t, base.CipherSuites)
	require.Empty(t, base.Curves)
}

func TestProfileForAccountPreservesExplicitExtensions(t *testing.T) {
	base := &Profile{
		Name:       "custom",
		Extensions: []uint16{0, 10, 11},
	}
	derived := base.ForAccount(42)

	require.Equal(t, []uint16{0, 10, 11}, derived.Extensions)
	require.Equal(t, []uint16{0, 10, 11}, base.Extensions)
}
