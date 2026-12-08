package main

import (
	"context"
	"log"
	"net/http"

	"github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	OK bool `json:"ok" goort:"non_sensitive"`
}

type OrderIn struct {
	Body struct {
		Count int64 `json:"count,string" goort:"required,min=1,max=9007199254740993,non_sensitive"`
	}
}

type OrderOut struct {
	ID    int64 `json:"id,string" goort:"non_sensitive"`
	Count int64 `json:"count,string" goort:"non_sensitive"`
}

func health(_ context.Context, _ goort.NoInput) (HealthOut, error) {
	return HealthOut{OK: true}, nil
}

func createOrder(_ context.Context, in OrderIn) (OrderOut, error) {
	if in.Body.Count == 409 {
		return OrderOut{}, goort.Fail("DUP")
	}
	return OrderOut{ID: 9007199254740993, Count: in.Body.Count}, nil
}

func main() {
	app, err := goort.New(
		goort.Options{AppID: "sdkexample"},
		goort.PublicGet(goort.PublicSpec{ID: "health.get", Path: "/health"}, health),
		goort.PublicPost(goort.PublicSpec{
			ID:   "orders.create",
			Path: "/orders",
			Errors: []goort.ErrorSpec{
				{Code: "DUP", Status: http.StatusConflict, Title: "Duplicate"},
			},
		}, createOrder),
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", app))
}
