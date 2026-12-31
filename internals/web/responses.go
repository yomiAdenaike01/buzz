package web

import (
	"encoding/json"
	"net/http"
)

func Err(w http.ResponseWriter, statusCode int, response string) {
	w.WriteHeader(statusCode)
	respond(w, map[string]any{"error": response})
}
func Ok(w http.ResponseWriter, response map[string]any) {
	w.WriteHeader(http.StatusOK)
	respond(w, response)
}

func JSON(w http.ResponseWriter, response any) {
	w.Header().Add("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	respond(w, response)
}

//	func writeErrJSON(w http.ResponseWriter, statusCode int, response []byte) {
//		w.WriteHeader(statusCode)
//		writeJSON(w, response)
//	}
func respond(w http.ResponseWriter, response any) {
	d, err := json.Marshal(response)
	if err != nil {
		panic(err)
	}
	w.Write(d)
}
