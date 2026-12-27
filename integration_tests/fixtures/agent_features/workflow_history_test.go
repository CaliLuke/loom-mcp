package agentfeatures_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
)

func readTemporalHistory(t *testing.T, filename string) *historypb.History {
	t.Helper()
	data := readWorkflowHistory(t, filename)
	history, err := client.HistoryFromJSON(bytes.NewReader(data), client.HistoryJSONOptions{})
	require.NoError(t, err, filename)
	return history
}

// Keep logical JSON names for the scenario checks in both engines.
func readWorkflowHistory(t *testing.T, filename string) []byte {
	t.Helper()
	f, err := os.OpenInRoot(".", filename+".gz")
	require.NoError(t, err)
	defer func() { assert.NoError(t, f.Close()) }()
	r, err := gzip.NewReader(f)
	require.NoError(t, err, filename)
	defer func() { assert.NoError(t, r.Close()) }()
	data, err := io.ReadAll(r)
	require.NoError(t, err, filename)
	return data
}

func writeWorkflowHistory(t *testing.T, filename string, data []byte) {
	t.Helper()
	require.False(t, t.Failed(), "failed assertions must not publish a history")
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, err := w.Write(append(data, '\n'))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	require.NoError(t, os.MkdirAll(filepath.Dir(filename), 0o750))
	require.NoError(t, os.WriteFile(filename+".gz", buf.Bytes(), 0o600))
}
