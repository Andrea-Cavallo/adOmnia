package main

import (
	"fmt"
	"log"
	"net/http"

	"example.com/fixture/internal/greet"
)

func main() {
	http.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, greet.Hello(r.URL.Query().Get("name")))
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", nil))
}
