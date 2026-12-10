//go:build !e2e

package main

import "userdirchanger_go/internal/core"

const automationBuild = false

func newUITestBackend() core.Backend { return nil }
