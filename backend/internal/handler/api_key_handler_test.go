//go:build unit

package handler

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpdateAPIKeyRequest_NullableGroupID(t *testing.T) {
	t.Run("omitted group_id leaves Set false", func(t *testing.T) {
		var req UpdateAPIKeyRequest
		require.NoError(t, json.Unmarshal([]byte(`{"name":"demo"}`), &req))
		require.False(t, req.GroupID.Set)
		require.Nil(t, req.GroupID.Value)
	})

	t.Run("explicit null sets Set true with nil Value", func(t *testing.T) {
		var req UpdateAPIKeyRequest
		require.NoError(t, json.Unmarshal([]byte(`{"group_id":null}`), &req))
		require.True(t, req.GroupID.Set)
		require.Nil(t, req.GroupID.Value)
	})

	t.Run("integer group_id sets Set true with value", func(t *testing.T) {
		var req UpdateAPIKeyRequest
		require.NoError(t, json.Unmarshal([]byte(`{"group_id":42}`), &req))
		require.True(t, req.GroupID.Set)
		require.NotNil(t, req.GroupID.Value)
		require.Equal(t, int64(42), *req.GroupID.Value)
	})
}
