package httpadapter

import (
	"net/http"
)

func Example() {
	handler := New(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, err := rw.Write([]byte("Hello world!"))
		if err != nil {
			return
		}
		rw.WriteHeader(http.StatusOK)
	}))
	_ = handler
}

func Example_serve_mux() {
	mux := http.NewServeMux()
	mux.HandleFunc("/hello", func(rw http.ResponseWriter, _ *http.Request) {
		_, err := rw.Write([]byte("Hello world!"))
		if err != nil {
			return
		}
		rw.WriteHeader(http.StatusOK)
	})
	handler := New(mux)
	_ = handler
}
