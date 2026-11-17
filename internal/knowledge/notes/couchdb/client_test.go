package couchdb

import (
	"testing"
)

func TestReplicationSurface(t *testing.T) {
	for _, op := range []struct {
		method, path string
		allowed      bool
	}{
		{"GET", "", true}, {"GET", "/_changes", true}, {"POST", "/_bulk_docs", true}, {"GET", "/Folder/界.md", true}, {"PUT", "/_local/checkpoint", true},
		{"DELETE", "", false}, {"PUT", "/_security", false}, {"PUT", "/_design/reka", false}, {"GET", "/../_users", false}, {"GET", "//_all_dbs", false}, {"GET", "/private.txt", false},
	} {
		if replicationMethod(op.method, op.path) != op.allowed {
			t.Errorf("%s %s", op.method, op.path)
		}
	}
	for _, body := range []string{`{"_id":"_design/attack","validate_doc_update":"function(){}"}`, `{"_id":"one.md","note_id":"safe","content":"ok","_attachments":{}}`, `{"_id":"../one.md","note_id":"safe","content":"ok"}`} {
		if validDocument([]byte(body), "") {
			t.Fatal("unsafe write accepted")
		}
	}
}
