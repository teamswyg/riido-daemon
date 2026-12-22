package userauth

import "testing"

func TestWorkspaceSelectionRequiresDistinctOfferedBrowserGrants(t *testing.T) {
	token := func(scope string) tokenResponse {
		return tokenResponse{TokenType: "Bearer", Scope: scope, AuthOrigin: AuthOriginBrowser, AccessToken: "access-" + scope, RefreshToken: "refresh-" + scope, ExpiresIn: 3600}
	}
	main := token(WorkWriteScope)
	offered := []string{WorkManageScope, CommentWriteScope}
	comment := token(CommentWriteScope)
	mixed := comment
	mixed.AuthOrigin = ""
	duplicate := comment
	duplicate.RefreshToken = main.RefreshToken
	for label, extras := range map[string][]tokenResponse{
		"unoffered": {token(WorkDatesScope)},
		"non-task":  {token("agent:execute")},
		"primary":   {main},
		"repeated":  {comment, comment},
		"origin":    {mixed},
		"shared":    {duplicate},
	} {
		t.Run(label, func(t *testing.T) {
			r := selectionResponse{tokenResponse: main, Additional: extras}
			if _, _, err := r.credentials(main.Scope, offered); err == nil {
				t.Fatal("accepted invalid additional grant")
			}
		})
	}
	for _, bad := range [][]string{{WorkWriteScope}, {"org:admin"}, {"read"}, {CommentWriteScope, CommentWriteScope}} {
		if validOffer(main.Scope, bad) {
			t.Fatal("invalid scope offered")
		}
	}
}
