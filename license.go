package tasks

import _ "embed"

//go:embed LICENSE
var license string

//go:embed NOTICE
var notice string

// License returns the attribution and MIT license shipped with Tasks.
func License() string { return notice + "\n" + license }
