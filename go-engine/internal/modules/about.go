// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

// About says what an app is, for the rows of an answer. A part that is not known is absent.
type About struct {
	// Kind is KindTool, or absent for an app, and also when the engine is not sure.
	Kind string `json:"kind,omitempty"`
}

// KindTool is a tool, a library, a runtime or a driver: a person does not open it as an app.
const KindTool = "tool"
