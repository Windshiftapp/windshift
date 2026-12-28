package scheduler

import (
	"context"
	"encoding/json"
	"errors"

	"windshift/internal/email"
	"windshift/internal/models"
	"windshift/internal/repository"
)

// ErrInvalidMessage indicates a permanent rejection before processing.
var ErrInvalidMessage = errors.New("routed email requires a sender and a message ID")

// DeliverRoutedEmail accepts a single MIME message addressed to an intake.
// Unlike a polled mailbox there is no UID, so a Message-ID is mandatory for
// the existing claim, deduplication and reply logic.
func (es *EmailScheduler) DeliverRoutedEmail(ctx context.Context, intakeID int, raw []byte) (email.ProcessingAction, error) {
	intake, err := repository.NewIntakeRepository(es.db).GetByID(ctx, intakeID)
	if err != nil {
		return "", err
	}
	if intake.Status != models.IntakeStatusEnabled {
		return "", repository.ErrNotFound
	}
	channel, err := repository.NewChannelRepository(es.db).FindByID(ctx, intake.MailboxID)
	if err != nil {
		return "", err
	}
	if channel.Type != "email" || channel.Direction != "inbound" || channel.Status != "enabled" || channel.PluginName != nil {
		return "", repository.ErrNotFound
	}
	var config models.ChannelConfig
	if err := json.Unmarshal([]byte(channel.Config), &config); err != nil {
		return "", err
	}
	if err := email.ValidateRoutedConfig(&config); err != nil {
		return "", err
	}
	msg := es.parser.Parse(&email.FetchedMessage{Raw: raw})
	if msg.From.Address == "" || msg.MessageID == "" {
		return "", ErrInvalidMessage
	}

	if _, err := es.getOrCreateChannelState(ctx, channel.ID); err != nil {
		return "", err
	}
	effective := intakeConfig(&config, intake)
	result, err := es.processor.ProcessEmailWithIntake(ctx, msg, channel.ID, 0, &effective, intake)
	if err != nil {
		es.recordError(ctx, channel.ID, err)
		return "", err
	}
	es.markChannelChecked(ctx, channel.ID)
	es.updateLastActivity(ctx, channel.ID)
	return result.Action, nil
}
