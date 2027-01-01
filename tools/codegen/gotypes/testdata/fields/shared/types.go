package shared

type Payload struct {
	*Details `json:",inline"`
	Common   `json:",inline"`
	origin   `json:",inline"`

	// Team has the Go name of a field in Common, and another name in JSON.
	Team string `json:"squad,omitempty"`
}

type Common struct {
	Team string `json:"team,omitempty"`
}

type origin struct {
	Source string `json:"source,omitempty"`
}

type Details struct {
	Owner string `json:"owner,omitempty"`
}
