package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"melechetai/internal/secure"
	"melechetai/internal/server"
	"melechetai/internal/store"
)

const accountUsage = `orchestrator account: manage accounts on the server (docs/sign-in.md)

  account add EMAIL [NAME]     a new account; the first one is the platform's admin
  account password EMAIL       choose a new password for an account; its sessions end
  account admin EMAIL [NAME]   the admin's account signs in with EMAIL from now on, with a new password
  account two-factor-off EMAIL turn off two-factor sign-in, for a person who lost their app and codes

Passwords are read from the terminal, or from standard input when it is not one.`

// account runs the account command. It needs the same settings as the
// server (it runs inside its container) but starts nothing else.
func account(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New(accountUsage)
	}
	cmd, email := args[0], strings.ToLower(strings.TrimSpace(args[1]))
	keys, err := secure.LoadKeys(must("MASTER_KEY_FILE"))
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, must("DATABASE_URL"), keys)
	if err != nil {
		return err
	}
	defer st.Close()
	pii, err := store.OpenPII(ctx, must("PII_DATABASE_URL"), keys)
	if err != nil {
		return err
	}
	defer pii.Close()
	if !strings.Contains(email, "@") {
		return fmt.Errorf("%q is not an email address", args[1])
	}
	find := func() (string, error) {
		id, err := pii.UserByEmail(ctx, email)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("no account signs in with %s", email)
		}
		return id, err
	}
	setPassword := func(id string) error {
		pw, err := readPassword()
		if err != nil {
			return err
		}
		if err := pii.SetPasswordHash(ctx, id, secure.HashPassword(pw)); err != nil {
			return err
		}
		return st.Q().DeleteSessionsOf(ctx, id, nil)
	}

	switch cmd {
	case "add":
		name := strings.TrimSpace(strings.Join(args[2:], " "))
		if name == "" {
			name = server.NameFrom(email)
		}
		pw, err := readPassword()
		if err != nil {
			return err
		}
		id, err := server.CreateAccount(ctx, st, pii, store.Profile{Email: email, Name: name, EmailConfirmed: true}, true)
		if errors.Is(err, store.ErrTaken) {
			return fmt.Errorf("an account already signs in with %s", email)
		} else if err != nil {
			return err
		}
		if err := pii.SetPasswordHash(ctx, id, secure.HashPassword(pw)); err != nil {
			return err
		}
		u, _ := st.Q().User(ctx, id)
		if u.IsAdmin {
			fmt.Printf("made the admin's account %s (%s)\n", email, id)
		} else {
			fmt.Printf("made the account %s (%s)\n", email, id)
		}
	case "password":
		id, err := find()
		if err != nil {
			return err
		}
		if err := setPassword(id); err != nil {
			return err
		}
		fmt.Printf("new password for %s; its sessions ended\n", email)
	case "admin":
		admin, err := st.Q().AdminUserID(ctx)
		if err != nil {
			return errors.New("there is no admin yet; use: account add EMAIL")
		}
		if other, err := pii.UserByEmail(ctx, email); err == nil && other != admin {
			return fmt.Errorf("another account already signs in with %s", email)
		}
		p, err := pii.Profile(ctx, "account-command", admin)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		p.Email, p.EmailConfirmed = email, true
		if name := strings.TrimSpace(strings.Join(args[2:], " ")); name != "" {
			p.Name = name
		}
		if p.Name == "" {
			p.Name = server.NameFrom(email)
		}
		if err := setPassword(admin); err != nil {
			return err
		}
		if err := pii.SaveProfile(ctx, "account-command", admin, p); err != nil {
			return err
		}
		fmt.Printf("the admin's account signs in with %s\n", email)
	case "two-factor-off":
		id, err := find()
		if err != nil {
			return err
		}
		if err := pii.DisableTOTP(ctx, id); err != nil {
			return err
		}
		if err := st.Q().DeleteSessionsOf(ctx, id, nil); err != nil {
			return err
		}
		fmt.Printf("two-factor sign-in is off for %s; its sessions ended\n", email)
	default:
		return errors.New(accountUsage)
	}
	return nil
}

func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on standard input")
		}
		return check(strings.TrimRight(line, "\r\n"))
	}
	fmt.Fprint(os.Stderr, "Password (10 characters or more, with a capital letter, a small letter, a number and a symbol, no spaces): ")
	a, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "Again: ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(a) != string(b) {
		return "", errors.New("the two passwords differ")
	}
	return check(string(a))
}

func check(pw string) (string, error) {
	if msg := secure.PasswordProblem(pw); msg != "" {
		return "", errors.New(msg)
	}
	return pw, nil
}
