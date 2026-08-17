package main

import (
	"log"
	"net/http"

	"clockmaintenance/internal/httpapi"
	"clockmaintenance/internal/service"
	"clockmaintenance/internal/store"
)

func main() {
	st := store.NewMemoryStore()
	svc := service.NewService(st)
	handler := httpapi.NewHandler(svc)

	log.Println("钟表机芯保养服务启动，监听 :8080")
	if err := http.ListenAndServe(":8080", handler); err != nil {
		log.Fatal(err)
	}
}
