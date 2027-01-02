package vendors

import "errors"

// QueryProvider is implemented by drivers that accept commands written by an AI, only to read.
type QueryProvider interface {
	// CheckQuery accepts one command that only reads and returns it ready to run. The error
	// explains the refusal and is safe to show.
	CheckQuery(command string) (string, error)
	// CheckReadOnly asks the device, through run, what the user that entered may do, and
	// returns an error unless it is certain that this user cannot change anything.
	CheckReadOnly(user string, run func(command string) (string, error)) error
}

var errUnknownUser = errors.New("O Mimic não conseguiu confirmar que o usuário deste equipamento só lê, então não fez a consulta. Ele precisa existir em /user do próprio equipamento, em um grupo sem write, policy e ftp.")
