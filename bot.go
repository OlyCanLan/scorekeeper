package main

// Bot holds the settings the command handlers need. Every slash-command and
// button handler is a method on *Bot, so it reads its role and channel IDs
// from b.cfg instead of the environment.
type Bot struct {
	cfg Config
}
