package whatsapp

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	qrcode "github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func init() {
	sql.Register("postgres", stdlib.GetDefaultDriver())
}

type Client struct {
	mu       sync.RWMutex
	store    *sqlstore.Container
	client   *whatsmeow.Client
	state    string
	qrBase64 string
	phone    string
	pushName string
	qrCancel context.CancelFunc
}

func New(ctx context.Context, pool *pgxpool.Pool, databaseURL string) (*Client, error) {
	if _, err := pool.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS whatsmeow`); err != nil {
		return nil, fmt.Errorf("create whatsmeow schema: %w", err)
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return nil, err
	}
	query := parsed.Query()
	query.Set("search_path", "whatsmeow")
	parsed.RawQuery = query.Encode()
	container, err := sqlstore.New(ctx, "postgres", parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("initialize whatsmeow store: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = container.Close()
		return nil, err
	}
	client := &Client{store: container, state: "close"}
	client.setClient(device)
	if device.ID != nil && !device.ID.IsEmpty() {
		if err := client.client.ConnectContext(ctx); err != nil {
			client.setState("OFFLINE")
		} else {
			client.setState("connecting")
		}
	}
	return client, nil
}

func (c *Client) setClient(device *store.Device) {
	client := whatsmeow.NewClient(device, nil)
	client.AddEventHandler(func(event any) {
		switch event.(type) {
		case *events.Connected:
			c.mu.Lock()
			c.state = "open"
			c.qrBase64 = ""
			if client.Store.ID != nil {
				c.phone = client.Store.ID.User
			}
			c.pushName = client.Store.PushName
			c.mu.Unlock()
		case *events.Disconnected:
			c.setState("close")
		case *events.LoggedOut:
			c.setState("close")
		}
	})
	c.mu.Lock()
	c.client = client
	c.mu.Unlock()
}

func (c *Client) Connect(ctx context.Context) (map[string]any, error) {
	c.mu.RLock()
	client := c.client
	c.mu.RUnlock()
	if client.IsConnected() {
		return c.Status(), nil
	}
	if client.Store.ID != nil && !client.Store.ID.IsEmpty() {
		if err := client.ConnectContext(ctx); err != nil {
			return nil, err
		}
		c.setState("connecting")
		return map[string]any{"state": "connecting"}, nil
	}
	qrCtx, cancel := context.WithCancel(context.Background())
	qrChannel, err := client.GetQRChannel(qrCtx)
	if err != nil {
		cancel()
		return nil, err
	}
	if err = client.ConnectContext(ctx); err != nil {
		cancel()
		return nil, err
	}
	c.mu.Lock()
	if c.qrCancel != nil {
		c.qrCancel()
	}
	c.qrCancel = cancel
	c.state = "connecting"
	c.mu.Unlock()
	go c.consumeQR(qrCtx, qrChannel)
	return map[string]any{"state": "connecting"}, nil
}

func (c *Client) consumeQR(ctx context.Context, codes <-chan whatsmeow.QRChannelItem) {
	for {
		select {
		case <-ctx.Done():
			return
		case item, ok := <-codes:
			if !ok {
				return
			}
			switch item.Event {
			case whatsmeow.QRChannelEventCode:
				png, err := qrcode.Encode(item.Code, qrcode.Medium, 256)
				if err == nil {
					c.mu.Lock()
					c.qrBase64 = base64.StdEncoding.EncodeToString(png)
					c.state = "connecting"
					c.mu.Unlock()
				}
			case "success":
				c.setState("open")
			case "timeout", "error":
				c.setState("close")
			}
		}
	}
}

func (c *Client) QR(ctx context.Context) (map[string]any, error) {
	c.mu.RLock()
	qr := c.qrBase64
	state := c.state
	c.mu.RUnlock()
	if qr == "" && state != "open" {
		if _, err := c.Connect(ctx); err != nil && !errors.Is(err, whatsmeow.ErrQRAlreadyConnected) {
			return nil, err
		}
		deadline := time.NewTimer(3 * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for qr == "" {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-deadline.C:
				goto ready
			case <-ticker.C:
				c.mu.RLock()
				qr, state = c.qrBase64, c.state
				c.mu.RUnlock()
				if state == "open" {
					goto ready
				}
			}
		}
	}
ready:
	c.mu.RLock()
	defer c.mu.RUnlock()
	return map[string]any{"base64": c.qrBase64, "estado": c.state}, nil
}

func (c *Client) Reconnect(ctx context.Context) (map[string]any, error) {
	c.mu.RLock()
	client := c.client
	c.mu.RUnlock()
	client.Disconnect()
	c.setState("close")
	return c.Connect(ctx)
}

func (c *Client) Disconnect(ctx context.Context) (map[string]any, error) {
	c.mu.RLock()
	client := c.client
	c.mu.RUnlock()
	if client.Store.ID != nil && !client.Store.ID.IsEmpty() && client.IsConnected() {
		if err := client.Logout(ctx); err != nil {
			return nil, err
		}
	} else {
		client.Disconnect()
	}
	if c.qrCancel != nil {
		c.qrCancel()
	}
	device := c.store.NewDevice()
	c.setClient(device)
	c.mu.Lock()
	c.state, c.qrBase64, c.phone, c.pushName = "close", "", "", ""
	c.mu.Unlock()
	return map[string]any{"disconnected": true}, nil
}

func (c *Client) SendText(ctx context.Context, phone, text string) (string, error) {
	phone = strings.TrimPrefix(phone, "+")
	phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(phone)
	jid, err := types.ParseJID(phone + "@" + types.DefaultUserServer)
	if err != nil {
		return "", err
	}
	c.mu.RLock()
	client := c.client
	c.mu.RUnlock()
	if !client.IsConnected() {
		return "", errors.New("WhatsApp não está conectado")
	}
	response, err := client.SendMessage(ctx, jid, &waE2E.Message{Conversation: &text})
	if err != nil {
		return "", err
	}
	return response.ID, nil
}

func (c *Client) Status() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	phone, name := any(nil), any(nil)
	if c.phone != "" {
		phone = c.phone
	}
	if c.pushName != "" {
		name = c.pushName
	}
	return map[string]any{"estado": c.state, "telefone": phone, "nome": name, "foto": nil}
}

func (c *Client) setState(state string) {
	c.mu.Lock()
	c.state = state
	c.mu.Unlock()
}

func (c *Client) Close() {
	c.mu.RLock()
	client := c.client
	c.mu.RUnlock()
	if c.qrCancel != nil {
		c.qrCancel()
	}
	if client != nil {
		client.Disconnect()
	}
	_ = c.store.Close()
}
