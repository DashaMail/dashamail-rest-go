// Send one transactional message to the explicitly configured test address.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	dashamail "github.com/DashaMail/dashamail-rest-go"
)

func main() {
	to := os.Getenv("DASHAMAIL_TEST_TO")
	from := os.Getenv("DASHAMAIL_TEST_FROM")
	if os.Getenv("DASHAMAIL_SEND_TEST") != "1" || to == "" || from == "" {
		log.Fatal("Set DASHAMAIL_TEST_TO, DASHAMAIL_TEST_FROM and DASHAMAIL_SEND_TEST=1 to send a real email")
	}
	c := dashamail.NewClient(os.Getenv("DASHAMAIL_API_KEY"))
	receipt, err := c.SendMessage(context.Background(), &dashamail.SendMessageParams{
		To: to, FromEmail: from, Subject: dashamail.String("DashaMail Go SDK"),
		Message: "<p>Проверка отправки через Go SDK DashaMail.</p>",
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Transaction ID:", receipt.Data.TransactionID)
}
