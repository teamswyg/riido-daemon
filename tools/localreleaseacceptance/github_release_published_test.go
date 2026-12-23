package main

import (
	"fmt"
	"testing"
)

func TestAuthenticatedReleaseListSkipsDraftsWithoutHidingBrokenPublication(t *testing.T) {
	for _, tc := range []struct {
		name   string
		assets []string
		want   string
	}{
		{"published assets", []string{expectedReleaseAsset(), "SHA256SUMS"}, statusPassed},
		{"missing checksum remains failure", []string{expectedReleaseAsset()}, statusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			published := releaseBody(tc.assets...)
			body := fmt.Sprintf("[{\"tag_name\":\"v-draft\",\"draft\":true,\"assets\":[]},%s]", published[1:len(published)-1])
			got, release := verifyGitHubLatest(t.Context(), releaseAPIServer(t, body))
			if got.Status != tc.want || release.TagName != "v-test" {
				t.Fatalf("status=%+v tag=%q", got, release.TagName)
			}
		})
	}
}
