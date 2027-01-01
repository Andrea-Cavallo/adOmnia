package codestudio

import (
	"context"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/remote"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

// RemoteTarget è un ambiente in cui eseguire run, test e comandi: distro WSL, host SSH o container.
type RemoteTarget = remote.Target
type ContainerInfo = remote.ContainerInfo

func (s *Service) InspectContainer(sessionID, name string) (ContainerInfo, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return ContainerInfo{}, err
	}
	return remote.InspectContainer(context.Background(), name, session.Project.RealPath)
}

// ListRemoteTargets elenca gli ambienti raggiungibili da questa macchina (WSL, ~/.ssh/config, docker ps).
func (s *Service) ListRemoteTargets() []RemoteTarget {
	return remote.Discover(context.Background())
}

// RefuseRunTargets makes every run stay on this machine: the Remote SSH helper is already on the server, and a
// WSL, SSH or container target of a shared configuration would start a second hop from there.
func (s *Service) RefuseRunTargets() { s.refuseRunTargets.Store(true) }

// runTarget: a project opened from \\wsl.localhost\<distro>\… runs its tools in that distro, the same one
// gopls uses, so build and test see the Linux toolchain. An explicit "Run on" wins.
func (s *Service) runTarget(session Session, current *RemoteTarget) *RemoteTarget {
	if current != nil || s.refuseRunTargets.Load() {
		return current
	}
	if share, ok := golang.WSLWorkspace(session.Project.RootPath); ok {
		return &RemoteTarget{Kind: remote.KindWSL, Name: share.Distro}
	}
	return nil
}

// applyRemote trasforma un comando locale nel comando che lo esegue nell'ambiente remoto della richiesta.
// L'ambiente locale resta al client (wsl.exe, ssh, docker: PATH, chiavi, socket); al processo remoto
// arrivano solo le variabili della configurazione.
func applyRemote(session Session, request RunRequest, spec CommandSpec) (CommandSpec, error) {
	if request.Remote == nil {
		return spec, nil
	}
	command, err := request.Remote.Wrap(session.Project.RealPath, spec.Executable, spec.Arguments, spec.WorkingDirectory, request.Environment, request.Secrets)
	if err != nil {
		return CommandSpec{}, fmt.Errorf("esecuzione su %s: %w", request.Remote.Label(), err)
	}
	spec.Executable, spec.Arguments, spec.DisplayCommand = command.Executable, command.Arguments, command.Display
	spec.Environment = mergeEnvironment(spec.Environment, command.Environment)
	return spec, nil
}
