package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

// refusal is a reason for the command not to run, safe to print.
type refusal struct{ message string }

func (r refusal) Error() string { return r.message }

var errCancelled = refusal{"\nCancelled, nothing changed."}

// askTwice reads a new password from a terminal without showing it.
func askTwice(stdin *os.File, stdout io.Writer) (string, error) {
	fd := int(stdin.Fd())
	old, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return "", refusal{"This needs a terminal to read the password (with Docker: docker exec -it)."}
	}
	silent := *old
	silent.Lflag &^= unix.ECHO
	silent.Lflag |= unix.ICANON | unix.ISIG
	silent.Iflag |= unix.ICRNL
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)
	if err := unix.IoctlSetTermios(fd, setTermios, &silent); err != nil {
		return "", err
	}
	// Restoring cannot be helped if it fails.
	defer func() { _ = unix.IoctlSetTermios(fd, setTermios, old) }()

	ask := func(label string) (string, error) {
		fmt.Fprint(stdout, label)
		type line struct {
			text string
			err  error
		}
		read := make(chan line, 1)
		go func() {
			var b strings.Builder
			one := make([]byte, 1)
			for {
				n, err := stdin.Read(one)
				if n == 1 && one[0] == '\n' {
					read <- line{text: b.String()}
					return
				}
				b.Write(one[:n])
				if err != nil {
					read <- line{err: err}
					return
				}
			}
		}()
		select {
		case <-interrupted:
			return "", errCancelled
		case l := <-read:
			if errors.Is(l.err, io.EOF) {
				return "", errCancelled
			}
			fmt.Fprintln(stdout)
			return l.text, l.err
		}
	}

	password, err := ask("New password: ")
	if err != nil {
		return "", err
	}
	if problem := passwordProblem(password); problem != "" {
		return "", refusal{problem}
	}
	again, err := ask("Repeat it: ")
	if err != nil {
		return "", err
	}
	if again != password {
		return "", refusal{"The two passwords are not the same."}
	}
	return password, nil
}

// ResetPasswordCommand is `reset-password <username>`, for the only
// administrator who is locked out. It is run on the server; the error is what
// to print before exiting with a failure.
func ResetPasswordCommand(args []string, stdin *os.File, stdout io.Writer) error {
	err := resetPasswordCommand(context.Background(), args, stdin, stdout)
	var refused refusal
	if err == nil || errors.As(err, &refused) {
		return err
	}
	// Database errors carry the bound values: only their description is printed.
	return errors.New(errs.Describe(err))
}

func resetPasswordCommand(ctx context.Context, args []string, stdin *os.File, stdout io.Writer) (err error) {
	if len(args) != 1 {
		return refusal{"Usage: reset-password <username>\nThe password is asked for; do not pass it as an argument."}
	}
	if _, err := unix.IoctlGetTermios(int(stdin.Fd()), getTermios); err != nil {
		return refusal{"This needs a terminal to read the password (with Docker: docker exec -it)."}
	}
	config, err := db.ReadConfig(os.Getenv)
	if err != nil {
		return refusal{err.Error()}
	}
	if !config.Postgres {
		if _, err := os.Stat(config.Path); errors.Is(err, fs.ErrNotExist) {
			return refusal{fmt.Sprintf("No database at %s. Set DATABASE_PATH to the one Kept uses.", config.Path)}
		}
	}
	d, err := db.Open(config)
	if err != nil {
		return err
	}
	db.Use(d)
	defer func() { err = errors.Join(err, d.Close()) }()
	if err := d.Migrate(ctx); err != nil {
		return err
	}
	user, err := FindUserToReset(ctx, args[0])
	if err != nil {
		return err
	}
	if user == nil {
		return refusal{"There is no user with that name."}
	}
	password, err := askTwice(stdin, stdout)
	if err != nil {
		return err
	}
	if _, err := ResetPasswordFromServer(ctx, user.Username, password); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Password changed for %s. They are signed out on every device.\n", user.Username)
	second, err := HasSecondFactor(ctx, user.ID)
	if second {
		fmt.Fprintln(stdout, "Two-step verification stays on for this account.")
	}
	return err
}
