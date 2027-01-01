package shared

type Payload struct {
	*Details `json:",inline"`
}

type Details struct {
	Owner string `json:"owner,omitempty"`
}
