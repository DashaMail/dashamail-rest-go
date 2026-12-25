// Explicitly authorized two-address import into a dedicated test list.
package main

import (
	"context"
	"fmt"
	dashamail "github.com/DashaMail/dashamail-rest-go"
	"log"
	"os"
	"strconv"
)

func main() {
	listID, err := strconv.ParseInt(os.Getenv("DASHAMAIL_TEST_LIST_ID"), 10, 64)
	first, second := os.Getenv("DASHAMAIL_TEST_EMAIL_1"), os.Getenv("DASHAMAIL_TEST_EMAIL_2")
	if err != nil || listID <= 0 || first == "" || second == "" || os.Getenv("DASHAMAIL_TEST_IMPORT") != "1" {
		log.Fatal("Set DASHAMAIL_TEST_LIST_ID, DASHAMAIL_TEST_EMAIL_1, DASHAMAIL_TEST_EMAIL_2 and DASHAMAIL_TEST_IMPORT=1")
	}
	batch, err := dashamail.JSONText([]map[string]string{{"email": first}, {"email": second}})
	if err != nil {
		log.Fatal(err)
	}
	c := dashamail.NewClient(os.Getenv("DASHAMAIL_API_KEY"))
	result, err := c.AddMembersBatch(context.Background(), listID, &dashamail.AddMembersBatchParams{Batch: batch})
	if err != nil {
		log.Fatal(err)
	}
	ids, err := result.Data.AcceptedIDs()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Accepted IDs: %d; updated: %d; unsubscribed: %d; bounced: %d; invalid: %d\n", len(ids), result.Data.Updated, result.Data.UnsubscribedCount, result.Data.BouncedCount, result.Data.FakeCount)
}
