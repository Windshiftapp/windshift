package main

import (
	"context"
	"errors"
	"strings"
	"syscall/js"
	"time"

	"windshift/internal/email"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/scheduler"
	"windshift/internal/server"
	"windshift/internal/smtp"

	"github.com/syumai/workers-go/cloudflare"
)

// localMail only accepts a deliberate selection of the offline relay. A
// real SMTP configuration must never appear to succeed in the simulator.
type localMail struct{}

// The scheduled handler waits for the native outbox's bounded drain.
func attachOutbox(run func(context.Context)) {
	binding := js.Global().Get("context").Get("binding")
	binding.Set("drainOutbox", js.FuncOf(func(_ js.Value, args []js.Value) any {
		done := args[0]
		go func() {
			run(context.Background())
			done.Invoke()
		}()
		return nil
	}))
}

func (localMail) Binding() models.MailBinding {
	return models.MailBinding{
		Name: "Cloudflare Email Service", Host: "mail.example.invalid", Port: 587,
		RoutingDomain: cloudflare.Getenv("MAIL_DOMAIN"),
	}
}

func (mail localMail) Validate(cfg *models.ChannelConfig) error {
	binding := mail.Binding()
	if cfg.SMTPHost != binding.Host || cfg.SMTPPort != binding.Port ||
		cfg.SMTPUsername != "" || cfg.SMTPPassword != "" || cfg.SMTPSkipTLSVerify {
		return errors.New("local email capture requires mail.example.invalid:587 without credentials or TLS overrides")
	}
	return smtp.ValidateTransport(cfg)
}

// This callback is private to the Worker's email handler. Browser requests
// cannot select an intake by sending headers to Windshift's HTTP router.
func attachMail(app *server.Server) {
	binding := js.Global().Get("context").Get("binding")
	binding.Set("receiveMail", js.FuncOf(func(_ js.Value, args []js.Value) any {
		id, data, done := args[0].Int(), args[1], args[2]
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			raw := make([]byte, data.Length())
			js.CopyBytesToGo(raw, data)
			action, err := app.DeliverRoutedEmail(ctx, id, raw)
			switch {
			case errors.Is(err, repository.ErrNotFound), errors.Is(err, email.ErrConfigNotReady):
				done.Invoke("Unknown intake")
			case errors.Is(err, scheduler.ErrInvalidMessage):
				done.Invoke("Invalid message")
			case err != nil, action == email.ActionDeferred, action == email.ActionError:
				done.Invoke("retry")
			case action == email.ActionRateLimited:
				done.Invoke("Too many messages")
			default:
				done.Invoke("")
			}
		}()
		return nil
	}))
}

func (localMail) Send(ctx context.Context, from, to string, message []byte) (smtp.DeliveryReceipt, error) {
	if err := ctx.Err(); err != nil {
		return smtp.DeliveryReceipt{}, err
	}
	sender := cloudflare.GetBinding("CAPTURE_EMAIL")
	if sender.Type() != js.TypeFunction {
		return smtp.DeliveryReceipt{}, errors.New("missing local email binding")
	}

	result := make(chan string, 1)
	var done js.Func
	done = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer done.Release()
		result <- args[0].String()
		return nil
	})
	sender.Invoke(from, to, string(message), done)
	select {
	case id := <-result:
		if id == "" {
			return smtp.DeliveryReceipt{}, errors.New("local email capture failed")
		}
		return smtp.DeliveryReceipt{RelayMessageID: strings.Trim(id, "<>")}, nil
	case <-ctx.Done():
		return smtp.DeliveryReceipt{}, ctx.Err()
	}
}
