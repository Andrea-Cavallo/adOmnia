package codestudio

import (
	"errors"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// camelCatalogPlan è il download del catalogo della versione Camel del progetto.
func (s *Service) camelCatalogPlan(sessionID string) (ServerInstallPreview, error) {
	index, err := s.CamelIndex(sessionID)
	if err != nil {
		return ServerInstallPreview{}, err
	}
	if !index.Detected {
		return ServerInstallPreview{}, errors.New("this project does not use Apache Camel")
	}
	return java.CamelCatalogInstallPlan(s.toolsRoot, index.CamelVersion())
}

// PreviewCamelCatalogInstall è il comando esatto che scarica il Camel Catalog, per la conferma.
func (s *Service) PreviewCamelCatalogInstall(sessionID string) (ServerInstallPreview, error) {
	return s.camelCatalogPlan(sessionID)
}

// InstallCamelCatalog scarica il catalogo della versione Camel del progetto dopo conferma esplicita, nella
// console Run. Il catalogo è un file di dati: nessun codice del progetto viene eseguito.
func (s *Service) InstallCamelCatalog(sessionID string, confirmed bool) (Execution, error) {
	if !confirmed {
		return Execution{}, errors.New("explicit confirmation required before downloading the Camel catalog")
	}
	session, err := s.session(sessionID)
	if err != nil {
		return Execution{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Execution{}, errors.New("trust the project before installing tools")
	}
	plan, err := s.camelCatalogPlan(sessionID)
	if err != nil {
		return Execution{}, err
	}
	return s.runInstallPlan(session, plan)
}

// CamelComponent è la scheda di un componente nel catalogo già scaricato (hover e completamento nell'editor).
func (s *Service) CamelComponent(sessionID, version, scheme string) (java.CamelComponent, error) {
	if _, err := s.session(sessionID); err != nil {
		return java.CamelComponent{}, err
	}
	catalog, err := java.LoadCamelCatalog(s.toolsRoot, version)
	if err != nil {
		return java.CamelComponent{}, err
	}
	component := catalog.Component(scheme)
	if component == nil {
		return java.CamelComponent{}, errors.New("unknown Camel component " + scheme)
	}
	return *component, nil
}
