package userapi

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// The GraphQL string is nullable. Keep the existing string API for renderers
// while distinguishing a missing value from an empty document in summaries.
func (d *Document) UnmarshalJSON(raw []byte) error {
	type wire Document
	var value struct {
		wire
		HTML *string `json:"HTMLContent"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	*d = Document(value.wire)
	d.nullHTML = value.HTML == nil
	if value.HTML != nil {
		d.HTMLContent = *value.HTML
	}
	return nil
}

func (w *Work) OmitBody() {
	if w.Document == nil {
		return
	}
	d := *w.Document
	d.omitted = true
	if !d.nullHTML {
		n := utf8.RuneCountInString(d.HTMLContent)
		d.chars = &n
	}
	d.HTMLContent = ""
	w.Document = &d
}

func hasBody(n *int) *bool {
	if n == nil {
		return nil
	}
	present := *n > 0
	return &present
}

func (d Document) MarshalJSON() ([]byte, error) {
	type wire Document
	if !d.omitted {
		// The CLI envelope preserves literal HTML for terminal readers.
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(wire(d)); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	return json.Marshal(struct {
		ID      string `json:"id"`
		Tip     string `json:"tiptapDocumentId"`
		Chars   *int   `json:"HTMLContent_chars"`
		Present *bool  `json:"has_body"`
		Omitted bool   `json:"HTMLContent_omitted"`
	}{d.ID, d.TiptapDocumentID, d.chars, hasBody(d.chars), true})
}

type meetingDocumentMetadata struct {
	ContentSameAsHTMLContent *bool   `json:"contentSameAsHTMLContent"`
	ID                       string  `json:"id"`
	TiptapDocumentID         *string `json:"tiptapDocumentId"`
	Chars                    *int    `json:"contentChars"`
}

type omittedMeetingContent struct {
	Chars   *int  `json:"content_chars"`
	Present *bool `json:"has_body"`
	Omitted bool  `json:"content_omitted"`
}

func (m *ReadMeeting) OmitBody() {
	if b := m.DescriptionBody; m.Description == nil && b != nil && b.Complete != nil && *b.Complete && (b.Status == "available" || b.Status == "empty") {
		m.Description = &b.Content
	}
	if meta := m.DocumentMetadata; meta != nil {
		m.Document = &MeetingDocument{ID: meta.ID, TiptapDocumentID: meta.TiptapDocumentID, omittedMeetingContent: &omittedMeetingContent{meta.Chars, hasBody(meta.Chars), true}}
	}
	m.DocumentMetadata = nil
	if m.ContentPage != nil && m.ContentPage.Part != "metadata" {
		m.ContentPage = nil
	}
	m.Body, m.AlternateBody, m.DescriptionBody = nil, nil, nil
}

// ApplyDocumentComparison only exposes a verified match for complete bodies.
// The optional links read in full view may identify a newer document.
func (m *ReadMeeting) ApplyDocumentComparison() {
	meta := m.DocumentMetadata
	m.DocumentMetadata = nil
	if meta == nil || meta.ID == "" || meta.TiptapDocumentID == nil || meta.ContentSameAsHTMLContent == nil || !*meta.ContentSameAsHTMLContent || m.Body == nil {
		return
	}
	for _, b := range []*ReadBodyPage{m.Body, m.AlternateBody} {
		if b != nil && (b.Complete == nil || !*b.Complete || b.Status != "available" && b.Status != "empty") {
			return
		}
	}
	if m.Document == nil {
		m.Document = &MeetingDocument{ID: meta.ID, TiptapDocumentID: meta.TiptapDocumentID}
	}
	if doc := m.Document; doc.ID == meta.ID && doc.TiptapDocumentID != nil && *doc.TiptapDocumentID == *meta.TiptapDocumentID {
		doc.ContentSameAsHTMLContent = true
	}
}
