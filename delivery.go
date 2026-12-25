package dashamail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrUnknownReceipt means the API returned a successful envelope without a usable
// transaction ID. Look up the original message ID in the journal before retrying.
var ErrUnknownReceipt = errors.New("dashamail: no transaction ID in success response; check journal before resending")

func (c *Client) sendReceipt(ctx context.Context, path string, body payload) (*Response[SendMessageData], error) {
	result, err := decode[SendMessageData](c, ctx, "POST", path, nil, body, false)
	if err != nil {
		if errors.Is(err, errMissingData) {
			return nil, ErrUnknownReceipt
		}
		return nil, err
	}
	if strings.TrimSpace(result.Data.TransactionID) == "" {
		return nil, ErrUnknownReceipt
	}
	return result, nil
}

// WaitForDelivery polls the existing transaction. A terminal bounce is returned
// as a status for the caller to inspect. This method never sends another message.
// A context deadline is required. Transient 404/4 is allowed while the API indexes the receipt.
func (c *Client) WaitForDelivery(ctx context.Context, transactionID string, interval time.Duration) (*Response[CheckMessageData], error) {
	if ctx == nil || interval <= 0 {
		return nil, invalidParam("context or interval")
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("dashamail: WaitForDelivery requires a context deadline")
	}
	if strings.TrimSpace(transactionID) == "" {
		return nil, invalidParam("transaction_id")
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		status, err := c.CheckMessage(ctx, transactionID)
		if err != nil {
			var api *APIError
			if !errors.As(err, &api) || api.StatusCode != 404 || api.Code != 4 {
				return nil, err
			}
		} else {
			item := status.Data.Data
			switch strings.ToLower(strings.TrimSpace(item.Statusname)) {
			case "delivered", "opened", "clicked", "bounced", "failed", "dropped", "complained", "unsubscribed":
				return status, nil
			}
			if item.Status == 3 || item.Status == 4 {
				return status, nil
			}
			if item.Status == 0 && item.Statusname == "" {
				return nil, fmt.Errorf("dashamail: missing transaction status")
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
