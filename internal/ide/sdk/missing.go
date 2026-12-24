package sdk

import "os/exec"

type missingTool string

// MissingTool is the error of a tool that is not installed. It matches exec.ErrNotFound.
func MissingTool(message string) error { return missingTool(message) }

func (m missingTool) Error() string { return string(m) }

func (m missingTool) Is(target error) bool { return target == exec.ErrNotFound }
