package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type NoteSpec struct {
	Text string   `json:"text"`
	Tags []string `json:"tags,omitempty"`
}

// Mode is how notes are matched.
// +enum
type Mode string

const (
	ModeExact Mode = "exact"
	ModeFuzzy Mode = "fuzzy"
)

type FindNotesRequestParams struct {
	// Text is what to look for.
	// +k8s:validation:minLength=2
	Text string   `json:"text"`
	Mode Mode     `json:"mode,omitempty"`
	Tags []string `json:"tags,omitempty"`
	// Limit is the most notes to return.
	Limit *int32 `json:"limit,omitempty"`
}

// FindNotesResponse gives the type the name that the route looks for.
type FindNotesResponse = FindResults

// FindResults holds a kind declared in Go and one declared in CUE.
type FindResults struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items   []Note   `json:"items"`
	Widgets []Widget `json:"widgets,omitempty"`
	Link    *Link    `json:"link,omitempty"`
}

type Link struct {
	URL string `json:"url"`
}

type SaveNoteRequestBody struct {
	Link Link `json:"link"`
}

type SaveNoteResponse = metav1.Status

type LatestNoteResponse = Note

type NoteLinksResponse struct {
	Links []Link `json:"links"`
}

type EmbeddedRequestParams struct {
	Link `json:",inline"`
}

type EmbeddedResponse struct{}

type NestedRequestParams struct {
	Link Link `json:"link"`
}

type NestedResponse struct{}

type ListResponse []Link
