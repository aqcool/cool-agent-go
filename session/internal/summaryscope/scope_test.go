package summaryscope

import (
	"testing"

	"github.com/aqcool/cool-agent-go/session"
	"github.com/stretchr/testify/require"
)

func TestScopeFilterKeyHelpers(t *testing.T) {
	t.Run("set and get scope filter key", func(t *testing.T) {
		sess := &session.Session{}
		SetScopeFilterKey(sess, "app/sub")
		require.Equal(t, "app/sub", GetScopeFilterKey(sess))
		require.Equal(t, "app/sub", sess.ServiceMeta[serviceMetaScopeFilterKey])
	})

	t.Run("ignore empty or nil input", func(t *testing.T) {
		require.Equal(t, "", GetScopeFilterKey(nil))

		sess := &session.Session{}
		SetScopeFilterKey(sess, "")
		require.Nil(t, sess.ServiceMeta)
		require.Equal(t, "", GetScopeFilterKey(sess))
	})
}
