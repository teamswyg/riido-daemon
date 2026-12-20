package userapi

import (
	"encoding/json"
	"testing"
)

func TestCommentFooterUnverifiedAndLossless(t *testing.T) {
	const footer = "<p>CLI로 작성 (출처 미확인)</p>"
	for body, want := range map[string]string{
		"<p>&lt;b&gt;&amp;<br>문장</p>" + footer: "<b>&\n문장",
		"<p>다른 글</p><p>첫 문장</p>" + footer:      "",
		"<p>plain</p>": "",
		"<p>CLI로 작성 (출처 미확인)</p>": "",
	} {
		b, err := json.Marshal(Comment{ID: "one", Body: body})
		var got map[string]any
		if err != nil || json.Unmarshal(b, &got) != nil || got["body"] != body || got["id"] != "one" {
			t.Fatal("original comment lost")
		}
		if want == "" && (got["inputText"] != nil || got["sourceLabel"] != nil) || want != "" && (got["inputText"] != want || got["sourceLabel"] != "CLI로 작성 (출처 미확인)") {
			t.Errorf("unexpected source: %s", b)
		}
	}
}
