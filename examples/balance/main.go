// Read account limits. Requires DASHAMAIL_API_KEY.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	dashamail "github.com/DashaMail/dashamail-rest-go"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := dashamail.NewClient(os.Getenv("DASHAMAIL_API_KEY"))
	balance, err := client.GetBalance(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Лимит адресов:", balance.Data.LimitMembers)
}
