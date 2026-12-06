package playground

import (
	"encoding/json/v2"
	"net/http"
)

// writeJSON answers with v as JSON. Every JSON answer of the playground goes
// through it, so they all carry the same Content-Type.
func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}
