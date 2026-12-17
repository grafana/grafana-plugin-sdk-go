package v1

// APIGroup is the widget kind's group.
const APIGroup = "widget.example.app"

// GroupVersion is the widget kind's group and version.
var GroupVersion = struct{ Group, Version string }{APIGroup, "v1"}
