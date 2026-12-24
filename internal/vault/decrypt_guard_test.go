package vault

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecryptRefusesDatabaseCredentialRefs(t *testing.T) {
	SetCredentialRefGuard(func(ref string) bool { return strings.Contains(ref, "db-cred") })
	defer SetCredentialRefGuard(nil)

	body := strings.NewReader(`{"ciphertext":"vault:age:db-cred","passphrase":"p"}`)
	request := httptest.NewRequest(http.MethodPost, "/vault/decrypt", body)
	recorder := httptest.NewRecorder()
	vaultDecryptHandler(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("database credential ref = %d, want %d (body: %s)", recorder.Code, http.StatusForbidden, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "stay in Go") {
		t.Fatalf("the refusal must say why: %s", recorder.Body.String())
	}

	// Un riferimento delle env-var non è toccato dal controllo: il flusso resta quello
	// del vault (qui si ferma solo perché il vault è chiuso, non perché è vietato).
	body = strings.NewReader(`{"ciphertext":"vault:age:env-ref","passphrase":""}`)
	request = httptest.NewRequest(http.MethodPost, "/vault/decrypt", body)
	recorder = httptest.NewRecorder()
	vaultDecryptHandler(recorder, request)
	if recorder.Code == http.StatusForbidden {
		t.Fatalf("environment refs must not be refused by the database guard: %d", recorder.Code)
	}
}

func TestDecryptWithoutGuardKeepsWorking(t *testing.T) {
	SetCredentialRefGuard(nil)
	body := strings.NewReader(`{"ciphertext":"vault:age:env-ref","passphrase":""}`)
	request := httptest.NewRequest(http.MethodPost, "/vault/decrypt", body)
	recorder := httptest.NewRecorder()
	vaultDecryptHandler(recorder, request)
	if recorder.Code == http.StatusForbidden {
		t.Fatalf("without a guard nothing is refused: %d", recorder.Code)
	}
}

func TestDecryptRefusesCanonicalAndNonCanonicalDatabaseRefs(t *testing.T) {
	encrypted, err := encryptWithAge("db-secret", "p")
	if err != nil {
		t.Fatal(err)
	}
	SetCredentialRefGuard(func(ref string) bool { return ref == "vault:"+encrypted })
	defer SetCredentialRefGuard(nil)

	middle := len(encrypted) / 2
	variants := map[string]string{
		"bare canonical renderer form": encrypted,
		"embedded newline":             encrypted[:middle] + "\n" + encrypted[middle:],
	}
	for name, ciphertext := range variants {
		t.Run(name, func(t *testing.T) {
			recorder := decryptResponse(ciphertext)
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("database credential ref = %d, want %d (body: %s)", recorder.Code, http.StatusForbidden, recorder.Body.String())
			}
		})
	}
}

func TestDecryptNormalizesNonCanonicalEnvironmentRefs(t *testing.T) {
	encrypted, err := encryptWithAge("env-secret", "p")
	if err != nil {
		t.Fatal(err)
	}
	SetCredentialRefGuard(func(string) bool { return false })
	defer SetCredentialRefGuard(nil)

	middle := len(encrypted) / 2
	recorder := decryptResponse(encrypted[:middle] + "\r\n" + encrypted[middle:])
	if recorder.Code != http.StatusOK {
		t.Fatalf("environment ref = %d, want %d (body: %s)", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "env-secret") {
		t.Fatalf("environment plaintext missing: %s", recorder.Body.String())
	}
}

func decryptResponse(ciphertext string) *httptest.ResponseRecorder {
	body := strings.NewReader(fmt.Sprintf(`{"ciphertext":%q,"passphrase":"p"}`, ciphertext))
	request := httptest.NewRequest(http.MethodPost, "/vault/decrypt", body)
	recorder := httptest.NewRecorder()
	vaultDecryptHandler(recorder, request)
	return recorder
}
