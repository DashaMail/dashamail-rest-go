// Look up an existing transaction. No message is sent or resubmitted.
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
	client := dashamail.NewClient(os.Getenv("DASHAMAIL_API_KEY"))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	receipt, err := client.WaitForDelivery(ctx, os.Getenv("DASHAMAIL_TRANSACTION_ID"), 5*time.Second)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Status: %d (%s); events: %d\n", receipt.Data.Data.Status, receipt.Data.Data.Statusname, len(receipt.Data.Log))
}
