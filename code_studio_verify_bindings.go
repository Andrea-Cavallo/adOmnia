package main

import "github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"

// PreviewVerification renders the test that would run one function with the given values, without running it.
func (g *GoIDE) PreviewVerification(sessionID string, request golang.VerifyRequest) (golang.VerifyPreview, error) {
	return g.service.PreviewVerification(sessionID, request)
}

// RunVerification runs the confirmed test and compares the real results with the expected ones.
func (g *GoIDE) RunVerification(sessionID string, request golang.VerifyRequest, confirmedSource string) (golang.VerifyResult, error) {
	return g.service.RunVerification(sessionID, request, confirmedSource)
}

// StopVerification stops the running verification of the session.
func (g *GoIDE) StopVerification(sessionID string) error {
	return g.service.StopVerification(sessionID)
}
