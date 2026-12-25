package database

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSSHLanguagesElasticsearchEncodedWritesNeedConfirmationBeforeNetwork(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	connection := dbConnectionRequest{Driver: "elasticsearch", DSN: server.URL}
	for _, path := range []string{"/logs/%5Fdelete_by_query", "/%5Fbulk", "/logs/%5Fupdate_by_query"} {
		_, err := runElasticsearchQuery(t.Context(), dbQueryRequest{
			Connection: connection,
			Query:      `{"method":"POST","path":"` + path + `"}`,
		})
		var confirmation confirmationError
		if !errors.As(err, &confirmation) {
			t.Errorf("%s without confirmation = %v", path, err)
		}
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("strict encoded writes reached the server %d times", got)
	}
}

func TestSSHLanguagesElasticsearchEncodedSearchRemainsARead(t *testing.T) {
	server := fakeES(t)
	defer server.Close()
	response, err := runElasticsearchQuery(t.Context(), dbQueryRequest{
		Connection: dbConnectionRequest{Driver: "elasticsearch", DSN: server.URL},
		Query:      `{"method":"POST","path":"/logs/%5Fsearch","body":{"query":{"match_all":{}}}}`,
		Limit:      2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Destructive || len(response.Rows) != 2 {
		t.Fatalf("encoded search = %+v", response)
	}
}
