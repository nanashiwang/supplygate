package repository

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

func TestDecompressResponseBodyZstdAndGzip(t *testing.T) {
	payload := "data: {\"hello\":\"world\"}\n\n"

	enc, err := zstd.NewWriter(nil)
	require.NoError(t, err)
	zstdBytes := enc.EncodeAll([]byte(payload), nil)
	require.NoError(t, enc.Close())
	resp := &http.Response{
		Header: http.Header{"Content-Encoding": []string{"zstd"}},
		Body:   io.NopCloser(bytes.NewReader(zstdBytes)),
	}
	decompressResponseBody(resp)
	out, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, payload, string(out))
	require.Empty(t, resp.Header.Get("Content-Encoding"))

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, err = gw.Write([]byte(payload))
	require.NoError(t, err)
	require.NoError(t, gw.Close())
	resp2 := &http.Response{
		Header: http.Header{"Content-Encoding": []string{"gzip"}},
		Body:   io.NopCloser(strings.NewReader(buf.String())),
	}
	decompressResponseBody(resp2)
	out2, err := io.ReadAll(resp2.Body)
	require.NoError(t, err)
	require.Equal(t, payload, string(out2))
}
