package agent

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFederationExpr_EvalName(t *testing.T) {
	f := &FederationExpr{}
	require.Equal(t, "federation configuration", f.EvalName())
}
