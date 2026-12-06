package main

import (
	"log"
	"net/http"

	handler "github.com/albinou/amapola-scw/functions/amapola-distribution"
)

func main() {
	log.Println("listening on http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", http.HandlerFunc(handler.Handle)))
}
