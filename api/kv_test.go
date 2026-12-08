package api

import (
	"encoding/json"
	"testing"
)

func TestValidateSession(t *testing.T) {
	tests := []struct {
		name string
		s    Session
		ok   bool
	}{
		{"absent", Session{}, true},
		{"valid", Session{ClientID: "c", Seq: 5, FirstPending: 3}, true},
		{"seq without client", Session{Seq: 1}, false},
		{"zero seq", Session{ClientID: "c"}, false},
		{"pending above seq", Session{ClientID: "c", Seq: 2, FirstPending: 3}, false},
	}
	for _, tt := range tests {
		if err := ValidateSession(tt.s); (err == nil) != tt.ok {
			t.Errorf("%s: ValidateSession(%+v) = %v, want ok=%v", tt.name, tt.s, err, tt.ok)
		}
	}
}

func TestSessionFieldsAreFlatOnTheWire(t *testing.T) {
	b, err := json.Marshal(PutRequest{Key: "k", Session: Session{ClientID: "c", Seq: 2, FirstPending: 1}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"key":"k","value":null,"client_id":"c","seq":2,"first_pending":1}`
	if string(b) != want {
		t.Fatalf("JSON = %s, want %s", b, want)
	}
}
