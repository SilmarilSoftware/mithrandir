// Package mithrandir holds the licence texts that ship with Mithrandir, so
// the binary can show them under Settings › About as well as shipping them
// beside it. They are embedded from the repository root, where `make gen`
// writes THIRD_PARTY_NOTICES and the image and release archives copy them
// from, so there is one copy of each.
package mithrandir

import _ "embed"

// License is Mithrandir's own licence, the Apache License 2.0.
//
//go:embed LICENSE
var License []byte

// Notice is Mithrandir's NOTICE file.
//
//go:embed NOTICE
var Notice []byte

// ThirdPartyNotices holds the licences and notices of the third-party code
// compiled into the binary and bundled into its web interface.
//
//go:embed THIRD_PARTY_NOTICES
var ThirdPartyNotices []byte
