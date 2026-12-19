package database

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func mongoQuery(t *testing.T, fake *fakeMongo, query string, confirm bool) (dbQueryResponse, error) {
	t.Helper()
	return runMongoQuery(context.Background(), dbQueryRequest{
		Connection: dbConnectionRequest{Driver: "mongodb", DSN: fake.uri(), Database: "shop", Collection: "users"},
		Query:      query,
		Confirm:    confirm,
		TimeoutMS:  5000,
	})
}

func mustMongo(t *testing.T, fake *fakeMongo, query string) dbQueryResponse {
	t.Helper()
	resp, err := mongoQuery(t, fake, query, true)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return resp
}

func TestMongoReadOperations(t *testing.T) {
	fake := startFakeMongo(t)

	find := mustMongo(t, fake, `{"operation":"find","filter":{"name":"Ada"},"projection":{"name":1},"sort":{"_id":-1},"skip":5,"limit":10,"collation":{"locale":"it"},"hint":"name_1"}`)
	if !find.Limited || len(find.Rows) != 2 || find.Rows[0]["name"] != "Ada" || find.StatementType != "MONGO FIND" || find.Destructive {
		t.Fatalf("find = %+v", find)
	}
	if len(find.Columns) < 3 {
		t.Fatalf("find columns = %v", find.Columns)
	}
	sent := fake.lastCall(t, "find")
	if lookup(sent, "find") != "users" || lookup(sent, "$db") != "shop" || lookup(sent, "skip") == nil || lookup(sent, "hint") != "name_1" {
		t.Fatalf("find command = %v", sent)
	}

	canonical := mustMongo(t, fake, `{"operation":"find","collection":"people","database":"crm","canonical":true}`)
	if len(canonical.Documents) != 2 || !strings.Contains(string(canonical.Documents[0]), `"$numberInt":"1"`) || canonical.RowsAffected != 2 {
		t.Fatalf("canonical = %+v", canonical)
	}
	if sent := fake.lastCall(t, "find"); lookup(sent, "find") != "people" || lookup(sent, "$db") != "crm" {
		t.Fatalf("collection/database override = %v", sent)
	}

	agg := mustMongo(t, fake, `{"operation":"aggregate","pipeline":[{"$match":{"x":1}}],"collation":{"locale":"en"},"hint":{"x":1}}`)
	if len(agg.Rows) != 1 || agg.Rows[0]["_id"] != "it" {
		t.Fatalf("aggregate = %+v", agg)
	}
	aggCanonical := mustMongo(t, fake, `{"operation":"aggregate","pipeline":[{"$match":{}}],"canonical":true}`)
	if len(aggCanonical.Documents) != 1 {
		t.Fatalf("canonical aggregate = %+v", aggCanonical)
	}

	count := mustMongo(t, fake, `{"operation":"countDocuments","filter":{"x":1},"collation":{"locale":"en"},"hint":"x_1"}`)
	if count.Rows[0]["count"] != int64(3) {
		t.Fatalf("count = %+v", count)
	}
	estimated := mustMongo(t, fake, `{"operation":"estimatedCount"}`)
	if estimated.Rows[0]["count"] != int64(5) {
		t.Fatalf("estimated = %+v", estimated)
	}

	colls := mustMongo(t, fake, `{"operation":"listCollections"}`)
	if len(colls.Rows) != 2 || colls.Rows[0]["capped"] != true || colls.Rows[1]["type"] != "view" || colls.Rows[1]["capped"] != false {
		t.Fatalf("collections = %+v", colls.Rows)
	}
	dbs := mustMongo(t, fake, `{"operation":"listDatabases"}`)
	if len(dbs.Rows) != 2 || dbs.Rows[1]["database"] != "shop" {
		t.Fatalf("databases = %+v", dbs.Rows)
	}

	// A read-only runCommand needs no confirmation and is not destructive.
	info, err := mongoQuery(t, fake, `{"operation":"runCommand","command":{"buildInfo":1}}`, false)
	if err != nil || info.Destructive || info.Rows[0]["version"] != "7.0.0" {
		t.Fatalf("buildInfo = %+v, %v", info, err)
	}
	infoCanonical := mustMongo(t, fake, `{"operation":"runCommand","command":{"ping":1},"canonical":true}`)
	if len(infoCanonical.Documents) != 1 || !strings.Contains(string(infoCanonical.Documents[0]), `"ok"`) {
		t.Fatalf("canonical command = %+v", infoCanonical)
	}
}

func TestMongoWriteOperations(t *testing.T) {
	fake := startFakeMongo(t)

	one := mustMongo(t, fake, `{"operation":"insertOne","document":{"_id":9,"name":"Grace"}}`)
	if one.RowsAffected != 1 || !one.Destructive || one.Rows[0]["insertedId"] == nil {
		t.Fatalf("insertOne = %+v", one)
	}
	many := mustMongo(t, fake, `{"operation":"insertMany","documents":[{"_id":1},{"_id":2},{"_id":3}]}`)
	if many.RowsAffected != 3 {
		t.Fatalf("insertMany = %+v", many)
	}
	if docs, _ := lookup(fake.lastCall(t, "insert"), "documents").(bson.A); len(docs) != 3 {
		t.Fatalf("insert documents = %v", docs)
	}

	upd := mustMongo(t, fake, `{"operation":"updateOne","filter":{"_id":1},"update":{"$set":{"a":1}},"upsert":true}`)
	if upd.RowsAffected != 1 || upd.Rows[0]["matched"] != int64(1) {
		t.Fatalf("updateOne = %+v", upd)
	}
	if _, err := mongoQuery(t, fake, `{"operation":"updateMany","update":{"$set":{"a":1}}}`, false); err == nil || !strings.Contains(err.Error(), "requires confirmation") {
		t.Fatalf("updateMany without confirm err = %v", err)
	}
	if updMany := mustMongo(t, fake, `{"operation":"updateMany","update":{"$set":{"a":1}}}`); updMany.Rows[0]["modified"] != int64(1) {
		t.Fatalf("updateMany = %+v", updMany)
	}

	if replaced := mustMongo(t, fake, `{"operation":"replaceOne","filter":{"_id":1},"document":{"name":"x"}}`); replaced.RowsAffected != 1 {
		t.Fatalf("replaceOne = %+v", replaced)
	}
	if del := mustMongo(t, fake, `{"operation":"deleteOne","filter":{"_id":1}}`); del.RowsAffected != 2 {
		t.Fatalf("deleteOne = %+v", del)
	}
	if del := mustMongo(t, fake, `{"operation":"deleteMany"}`); del.RowsAffected != 2 {
		t.Fatalf("deleteMany = %+v", del)
	}

	if created := mustMongo(t, fake, `{"operation":"createCollection","collection":"logs"}`); created.RowsAffected != 1 {
		t.Fatalf("create = %+v", created)
	}
	if dropped := mustMongo(t, fake, `{"operation":"dropCollection"}`); dropped.RowsAffected != 1 {
		t.Fatalf("drop = %+v", dropped)
	}
	if _, err := mongoQuery(t, fake, `{"operation":"dropDatabase"}`, false); err == nil {
		t.Fatal("dropDatabase must require confirmation")
	}
	if dropped := mustMongo(t, fake, `{"operation":"dropDatabase"}`); dropped.RowsAffected != 1 {
		t.Fatalf("dropDatabase = %+v", dropped)
	}
	if _, err := mongoQuery(t, fake, `{"operation":"runCommand","command":{"dropDatabase":1}}`, false); err == nil {
		t.Fatal("a write runCommand must require confirmation")
	}

	// replaceOne on a document that is gone reports it.
	fake.reply("update", bson.D{{Key: "n", Value: int32(0)}, {Key: "nModified", Value: int32(0)}})
	if _, err := mongoQuery(t, fake, `{"operation":"replaceOne","filter":{"_id":1},"document":{"name":"x"}}`, true); err == nil || !strings.Contains(err.Error(), "document not found") {
		t.Fatalf("replace missing err = %v", err)
	}
}

func TestMongoOperationErrors(t *testing.T) {
	fake := startFakeMongo(t)
	noCollection := func(query string) {
		t.Helper()
		_, err := runMongoQuery(context.Background(), dbQueryRequest{
			Connection: dbConnectionRequest{Driver: "mongodb", DSN: fake.uri()},
			Query:      query, Confirm: true,
		})
		if err == nil || !strings.Contains(err.Error(), "requires collection") {
			t.Fatalf("%s err = %v", query, err)
		}
	}
	for _, op := range []string{"find", "aggregate", "insertOne", "insertMany", "updateOne", "replaceOne", "deleteOne", "count", "estimatedCount", "createCollection", "dropCollection"} {
		noCollection(`{"operation":"` + op + `"}`)
	}

	cases := map[string]string{
		`{"operation":"find","filter":{"$bad`:                           "must be JSON",
		`{"operation":""}`:                                              "requires operation",
		`{"operation":"teleport"}`:                                      "unsupported MongoDB operation",
		`{"operation":"find","filter":{"a":{"$oid":"zz"}}}`:             "invalid filter",
		`{"operation":"find","projection":{"a":{"$oid":"zz"}}}`:         "invalid projection",
		`{"operation":"find","sort":{"a":{"$oid":"zz"}}}`:               "invalid sort",
		`{"operation":"find","collation":{"strength":1}}`:               "locale is required",
		`{"operation":"aggregate"}`:                                     "pipeline array is required",
		`{"operation":"aggregate","pipeline":["x"]}`:                    "",
		`{"operation":"aggregate","pipeline":[{}],"hint":{"$bad":`:      "must be JSON",
		`{"operation":"aggregate","pipeline":[{}],"collation":{"x":1}}`: "invalid collation",
		`{"operation":"count","hint":{"a":{"$oid":"zz"}}}`:              "invalid hint",
		`{"operation":"count","filter":{"a":{"$oid":"zz"}}}`:            "invalid filter",
		`{"operation":"insertOne","document":{"a":{"$oid":"zz"}}}`:      "invalid document",
		`{"operation":"insertMany"}`:                                    "documents array is required",
		`{"operation":"insertMany","documents":["x"]}`:                  "",
		`{"operation":"updateOne","update":{"a":{"$oid":"zz"}}}`:        "invalid update",
		`{"operation":"updateOne","filter":{"a":{"$oid":"zz"}}}`:        "invalid filter",
		`{"operation":"replaceOne","document":{}}`:                      "requires a valid filter",
		`{"operation":"replaceOne","filter":{}}`:                        "requires a valid document",
		`{"operation":"deleteOne","filter":{"a":{"$oid":"zz"}}}`:        "invalid filter",
		`{"operation":"runCommand","command":{"a":{"$oid":"zz"}}}`:      "invalid command",
	}
	for query, want := range cases {
		_, err := mongoQuery(t, fake, query, true)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s err = %v, want %q", query, err, want)
		}
	}

	// Server-side failures surface for every operation.
	for _, cmd := range []string{"find", "aggregate", "insert", "update", "delete", "count", "listCollections", "listDatabases", "create", "drop", "dropDatabase", "buildInfo"} {
		fake.fail(cmd, "server says no")
	}
	for _, query := range []string{
		`{"operation":"find"}`, `{"operation":"aggregate","pipeline":[{}]}`, `{"operation":"countDocuments"}`,
		`{"operation":"estimatedCount"}`, `{"operation":"insertOne","document":{}}`, `{"operation":"insertMany","documents":[{}]}`,
		`{"operation":"updateOne","update":{"$set":{"a":1}}}`, `{"operation":"updateMany","update":{"$set":{"a":1}}}`,
		`{"operation":"replaceOne","filter":{},"document":{}}`, `{"operation":"deleteOne"}`, `{"operation":"deleteMany"}`,
		`{"operation":"listCollections"}`, `{"operation":"listDatabases"}`, `{"operation":"createCollection"}`,
		`{"operation":"dropCollection"}`, `{"operation":"dropDatabase"}`, `{"operation":"runCommand","command":{"buildInfo":1}}`,
	} {
		if _, err := mongoQuery(t, fake, query, true); err == nil {
			t.Errorf("%s: server failure not reported", query)
		}
	}
}

func TestMongoConnectionThroughHandlersAndManager(t *testing.T) {
	fake := startFakeMongo(t)

	// Field-based connection: host, port and options build the URI.
	cfg := dbConnectionRequest{Driver: "mongo", Host: "127.0.0.1", Port: fake.port(), Options: "?directConnection=true", Database: "shop"}
	client, db, err := openMongoDatabase(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if db.Name() != "shop" {
		t.Fatalf("database = %s", db.Name())
	}
	if err := client.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Without a database name the admin database is used.
	client, db, err = openMongoDatabase(context.Background(), dbConnectionRequest{DSN: fake.uri()})
	if err != nil || db.Name() != "admin" {
		t.Fatalf("default database = %v, %v", db, err)
	}
	_ = client.Disconnect(context.Background()) // best effort in a test

	if _, _, err := openMongoDatabase(context.Background(), dbConnectionRequest{Host: "h", Options: "a=%zz"}); err == nil || !strings.Contains(err.Error(), "invalid connection options") {
		t.Fatalf("bad options err = %v", err)
	}

	// The HTTP query handler routes Mongo requests through the managed connection.
	id := "mongo-" + t.Name()
	t.Cleanup(func() { connections.disconnect(id) })
	out := decodeQueryResponse(t, serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{
		Connection: dbConnectionRequest{ID: id, Driver: "mongodb", DSN: fake.uri(), Collection: "users"},
		Query:      `{"operation":"find"}`,
	}))
	if len(out.Rows) != 2 || out.Driver != "mongodb" {
		t.Fatalf("handler find = %+v", out)
	}
	if connections.status(id).State != "connected" {
		t.Fatalf("status = %+v", connections.status(id))
	}

	m := newConnectionManager()
	h, release, err := m.acquire(context.Background(), dbConnectionRequest{ID: "m", Driver: "mongodb", DSN: fake.uri()})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	release()
	m.Close()
	if h.mongo != nil {
		t.Fatal("Close must disconnect the Mongo client")
	}
}

func TestMongoHelpers(t *testing.T) {
	if isScramSHA1Unavailable(nil) {
		t.Fatal("nil error")
	}
	if !isScramSHA1Unavailable(errString("auth error: SCRAM-SHA-1 ... MechanismUnavailable")) {
		t.Fatal("SCRAM-SHA-1 unavailable not recognised")
	}
	for op, want := range map[string][2]bool{
		"find": {false, false}, "insertone": {true, false}, "deletemany": {true, true},
		"dropdatabase": {true, true}, "runcommand": {true, true},
	} {
		if d, s := mongoDestructiveOperation(op); d != want[0] || s != want[1] {
			t.Errorf("%s = %v,%v", op, d, s)
		}
	}
	for _, c := range []struct {
		req  int
		cmd  int64
		want int64
	}{{0, 0, 200}, {50, 0, 50}, {50, 7, 7}, {9000, 0, 5000}} {
		if got := mongoQueryLimit(c.req, c.cmd); got != c.want {
			t.Errorf("mongoQueryLimit(%d,%d) = %d", c.req, c.cmd, got)
		}
	}
	if got := mongoValue(bson.A{int32(1), "x"}); got == nil {
		t.Fatal("mongoValue lost the array")
	}
	if got := columnsFromRows([]map[string]any{{"a": 1}, {"a": 2, "b": 3}}); len(got) != 2 {
		t.Fatalf("columns = %v", got)
	}
	if mongoSpecCapped(nil) || mongoSpecCapped(bson.Raw(mustBSON(t, bson.D{{Key: "x", Value: 1}}))) {
		t.Fatal("capped without the field")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func mustBSON(t *testing.T, doc bson.D) []byte {
	t.Helper()
	out, err := bson.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
