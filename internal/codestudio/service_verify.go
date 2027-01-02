package codestudio

import (
	"errors"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

// PreviewVerification renders the test that would run one function with the given values. Nothing runs.
func (s *Service) PreviewVerification(sessionID string, request golang.VerifyRequest) (golang.VerifyPreview, error) {
	session, err := s.verificationSession(sessionID)
	if err != nil {
		return golang.VerifyPreview{}, err
	}
	return golang.PreviewVerification(session.Project.RealPath, request)
}

// RunVerification runs the test the user confirmed and compares the real results with the expected ones.
func (s *Service) RunVerification(sessionID string, request golang.VerifyRequest, confirmedSource string) (golang.VerifyResult, error) {
	// Reserved before the trust check: a session closed or revoked from here on stops this run.
	ctx, end, err := s.verifications.Begin(sessionID)
	if err != nil {
		return golang.VerifyResult{}, err
	}
	defer end()
	session, err := s.verificationSession(sessionID)
	if err != nil {
		return golang.VerifyResult{}, err
	}
	binary, err := s.toolchain.GoBinary(session.ID)
	if err != nil {
		return golang.VerifyResult{}, errors.New("go unavailable: detect or configure the toolchain before verifying")
	}
	environment, err := s.executionEnvironment(session.ID, golang.ID, nil)
	if err != nil {
		return golang.VerifyResult{}, err
	}
	command := golang.VerifyCommand{Root: session.Project.RealPath, Binary: binary, Environment: environment}
	return golang.RunVerification(ctx, command, request, confirmedSource)
}

// StopVerification stops the running verification of a session, if any, with every process it started.
func (s *Service) StopVerification(sessionID string) error {
	s.verifications.Stop(sessionID)
	return nil
}

func (s *Service) verificationSession(sessionID string) (Session, error) {
	// The Remote SSH helper does not offer the methods either; this holds if its allowlist ever changes.
	if s.refuseRunTargets.Load() {
		return Session{}, errors.New("verification is not available in Remote SSH folders")
	}
	session, err := s.session(sessionID)
	if err != nil {
		return Session{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Session{}, errors.New("explicitly authorize the tools for this project")
	}
	return session, nil
}
