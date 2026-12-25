// Walk address books in pages without loading the complete account into memory.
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
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := dashamail.NewClient(os.Getenv("DASHAMAIL_API_KEY"))
	const limit = 100
	for offset := int64(0); ; offset += limit {
		page, err := c.GetLists(ctx, &dashamail.GetListsParams{Limit: dashamail.Int(limit), Offset: dashamail.Int(offset)})
		if err != nil {
			log.Fatal(err)
		}
		for _, list := range page.Data {
			fmt.Println(list.ID, list.Name)
		}
		if len(page.Data) < limit {
			return
		}
	}
}
