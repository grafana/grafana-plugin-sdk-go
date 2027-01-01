package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// NoteSeverity is how important a note is.
// +enum
type NoteSeverity string

const (
	NoteSeverityInfo    NoteSeverity = "info"
	NoteSeverityWarning NoteSeverity = "warning"
)

// WidgetNoteSpec is a remark about a widget.
type WidgetNoteSpec struct {
	// Widget is the name of the widget the note is about.
	Widget string `json:"widget"`
	// Text is the note, in Markdown.
	// +k8s:validation:minLength=1
	Text     string       `json:"text"`
	Severity NoteSeverity `json:"severity,omitempty"`
}

// WidgetNoteStatus says what became of the note.
type WidgetNoteStatus struct {
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// SummarizeNotesRequestParams are the query parameters of the route summarizeNotes.
type SummarizeNotesRequestParams struct {
	// Severity selects the notes to list. Without it, none are.
	Severity NoteSeverity `json:"severity,omitempty"`
}

// SummarizeNotesRequestBody holds the notes to summarize.
type SummarizeNotesRequestBody struct {
	Notes []WidgetNoteSpec `json:"notes"`
}

// SummarizeNotesResponse is the summary.
type SummarizeNotesResponse struct {
	Count int              `json:"count"`
	Notes []WidgetNoteSpec `json:"notes,omitempty"`
}
