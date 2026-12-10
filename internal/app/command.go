package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/urfave/cli/v3"

	"code/crawler"
)

var (
	ErrTooManyArguments = errors.New("too many arguments")
	ErrInvalidRootURL   = crawler.ErrInvalidRootURL
	ErrInvalidDepth     = crawler.ErrInvalidDepth
	ErrInvalidRetries   = crawler.ErrInvalidRetries
	ErrInvalidDelay     = crawler.ErrInvalidDelay
	ErrInvalidTimeout   = crawler.ErrInvalidTimeout
	ErrInvalidRPS       = errors.New("invalid RPS value")
	ErrInvalidWorkers   = errors.New("invalid workers")
	ErrFailedToWrite    = errors.New("failed to write")
)

// BuildCommand build crawler command
func BuildCommand() *cli.Command {
	flags := processFlags([]cli.Flag{
		&cli.IntFlag{
			Name:  "depth",
			Usage: "crawl depth",
			Value: 10,
		},
		&cli.IntFlag{
			Name:  "retries",
			Usage: "number of retries for failed requests",
			Value: 1,
		},
		&cli.StringFlag{
			Name:  "delay",
			Usage: "delay between requests (example: 200ms, 1s)",
			Value: "0s",
		},
		&cli.StringFlag{
			Name:  "timeout",
			Usage: "per-request timeout",
			Value: "15s",
		},
		&cli.IntFlag{
			Name:  "rps",
			Usage: "limit requests per second (overrides delay)",
			Value: 0,
		},
		&cli.StringFlag{
			Name:  "user-agent",
			Usage: "custom user agent",
		},
		&cli.IntFlag{
			Name:  "workers",
			Usage: "number of concurrent workers",
			Value: 4,
		},
	})

	return &cli.Command{
		Name:      "hexlet-go-crawler",
		Usage:     "analyze a website structure",
		UsageText: "hexlet-go-crawler [global options] <url>",
		Arguments: []cli.Argument{
			&cli.StringArg{
				Name:      "url",
				UsageText: "<url>",
				Required:  true,
			},
		},
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			opts, err := parseOptions(cmd)
			if err != nil {
				return exitWithError(cmd, incorrectUsageError(err), true)
			}

			opts.HTTPClient = &http.Client{}
			opts.IndentJSON = true

			output, err := crawler.Analyze(ctx, opts)
			if err != nil && !isContextError(err) {
				err = wrapCrawlerError(err)
				return exitWithError(cmd, incorrectUsageError(err), true)
			}

			_, err = fmt.Fprintln(cmd.Root().Writer, string(output))
			if err != nil {
				err = fmt.Errorf("%w: %w", ErrFailedToWrite, err)
				return exitWithError(cmd, err, false)
			}

			return nil
		},
		Flags: flags,
	}
}

func processFlags(flags []cli.Flag) []cli.Flag {
	for _, flag := range flags {
		switch v := flag.(type) {
		case *cli.StringFlag:
			// NOTE: do not show quotes for default values
			v.DefaultText = v.Value
		}
	}

	return flags
}

func parseOptions(cmd *cli.Command) (crawler.Options, error) {
	extraAguments := cmd.Args().Len()
	expectedArguments := 1
	gotArguments := expectedArguments + extraAguments

	if extraAguments > 0 {
		return crawler.Options{}, fmt.Errorf("%w: expected 1 argument, got %d", ErrTooManyArguments, gotArguments)
	}

	rootURL := cmd.StringArg("url")

	depth := cmd.Int("depth")

	retries := cmd.Int("retries")

	delay, err := time.ParseDuration(cmd.String("delay"))
	if err != nil {
		return crawler.Options{}, fmt.Errorf("%w: failed to parse: %w", ErrInvalidDelay, err)
	}

	timeout, err := time.ParseDuration(cmd.String("timeout"))
	if err != nil {
		return crawler.Options{}, fmt.Errorf("%w: failed to parse: %w", ErrInvalidTimeout, err)
	}

	workers := cmd.Int("workers")

	userAgent := cmd.String("user-agent")

	rps := cmd.Int("rps")
	if rps < 0 {
		return crawler.Options{}, fmt.Errorf("%w: negative value %d", ErrInvalidRPS, rps)
	}

	if rps > 0 {
		delay = time.Second / time.Duration(rps)
	}

	opts := crawler.Options{
		URL:         rootURL,
		Depth:       depth,
		Retries:     retries,
		Delay:       delay,
		Timeout:     timeout,
		Concurrency: workers,
		UserAgent:   userAgent,
	}

	return opts, nil
}

func exitWithError(cmd *cli.Command, err error, showHelp bool) error {
	_, writeErr := fmt.Fprintf(cmd.ErrWriter, "%s\n\n", err.Error())
	if writeErr != nil {
		return fmt.Errorf("%w: %w", ErrFailedToWrite, err)
	}

	if showHelp {
		err := cli.ShowAppHelp(cmd)
		if err != nil {
			return err
		}
	}

	cli.OsExiter(1)

	return err
}

func wrapCrawlerError(err error) error {
	switch {
	case errors.Is(err, crawler.ErrInvalidConcurrency):
		return fmt.Errorf("%w: %w", ErrInvalidWorkers, err)
	default:
		return err
	}
}

const incorrectUsageMessagePrefix = "Incorrect Usage"

func incorrectUsageError(err error) error {
	return fmt.Errorf("%s: %w", incorrectUsageMessagePrefix, err)
}

func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
