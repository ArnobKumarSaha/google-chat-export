package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const scope = "https://www.googleapis.com/auth/chat.messages.readonly"

type message struct {
	Name       string `json:"name"`
	CreateTime string `json:"createTime"`
	Text       string `json:"text"`
	Sender     struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
	} `json:"sender"`
	Thread struct {
		Name string `json:"name"`
	} `json:"thread"`
}

type listMessagesResponse struct {
	Messages      []message `json:"messages"`
	NextPageToken string    `json:"nextPageToken"`
}

type space struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	SpaceType   string `json:"spaceType"`
}

type listSpacesResponse struct {
	Spaces        []space `json:"spaces"`
	NextPageToken string  `json:"nextPageToken"`
}

func main() {
	var (
		spaceID     = flag.String("space", "", "space ID, e.g. spaces/AAQAeVUIeeE")
		after       = flag.String("after", "", "RFC3339 timestamp, e.g. 2026-06-11T18:56:00+06:00")
		out         = flag.String("out", "messages.jsonl", "output file")
		format      = flag.String("format", "jsonl", "output format: jsonl or md")
		credentials = flag.String("credentials", "credentials.json", "OAuth client credentials file")
		listSpaces  = flag.Bool("list-spaces", false, "list spaces and exit")
	)
	flag.Parse()

	ctx := context.Background()
	client, err := newClient(ctx, *credentials)
	if err != nil {
		fatal("auth: %v", err)
	}

	if *listSpaces {
		if err := printSpaces(client); err != nil {
			fatal("list spaces: %v", err)
		}
		return
	}

	if *spaceID == "" || *after == "" {
		fatal("--space and --after are required")
	}
	if _, err := time.Parse(time.RFC3339, *after); err != nil {
		fatal("invalid --after timestamp: %v", err)
	}

	msgs, err := fetchMessages(client, *spaceID, *after)
	if err != nil {
		fatal("fetch: %v", err)
	}

	if err := writeOutput(msgs, *out, *format); err != nil {
		fatal("write: %v", err)
	}
	fmt.Printf("wrote %d messages to %s\n", len(msgs), *out)
}

func newClient(ctx context.Context, credentialsFile string) (*http.Client, error) {
	data, err := os.ReadFile(credentialsFile)
	if err != nil {
		return nil, err
	}
	config, err := google.ConfigFromJSON(data, scope)
	if err != nil {
		return nil, err
	}

	tokenFile := filepath.Join(os.Getenv("HOME"), ".config", "chat-export", "token.json")
	token, err := loadToken(tokenFile)
	if err != nil {
		token, err = authorize(ctx, config)
		if err != nil {
			return nil, err
		}
		if err := saveToken(tokenFile, token); err != nil {
			return nil, err
		}
	}
	return config.Client(ctx, token), nil
}

func authorize(ctx context.Context, config *oauth2.Config) (*oauth2.Token, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	config.RedirectURL = fmt.Sprintf("http://%s/callback", listener.Addr())

	codeCh := make(chan string, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}
		fmt.Fprintln(w, "authorized, you can close this tab")
		codeCh <- code
	})}
	go server.Serve(listener)
	defer server.Close()

	authURL := config.AuthCodeURL("state", oauth2.AccessTypeOffline)
	fmt.Printf("open in browser:\n%s\n", authURL)
	exec.Command("open", authURL).Start()

	select {
	case code := <-codeCh:
		return config.Exchange(ctx, code)
	case <-time.After(5 * time.Minute):
		return nil, fmt.Errorf("timed out waiting for authorization")
	}
}

func loadToken(path string) (*oauth2.Token, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var token oauth2.Token
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, err
	}
	return &token, nil
}

func saveToken(path string, token *oauth2.Token) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(token)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func fetchMessages(client *http.Client, spaceID, after string) ([]message, error) {
	var all []message
	pageToken := ""
	for {
		params := url.Values{
			"filter":   {fmt.Sprintf("createTime > %q", after)},
			"pageSize": {"1000"},
			"orderBy":  {"createTime ASC"},
		}
		if pageToken != "" {
			params.Set("pageToken", pageToken)
		}
		endpoint := fmt.Sprintf("https://chat.googleapis.com/v1/%s/messages?%s", spaceID, params.Encode())

		var resp listMessagesResponse
		if err := getJSON(client, endpoint, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Messages...)
		if resp.NextPageToken == "" {
			return all, nil
		}
		pageToken = resp.NextPageToken
	}
}

func printSpaces(client *http.Client) error {
	pageToken := ""
	for {
		endpoint := "https://chat.googleapis.com/v1/spaces?pageSize=1000"
		if pageToken != "" {
			endpoint += "&pageToken=" + url.QueryEscape(pageToken)
		}
		var resp listSpacesResponse
		if err := getJSON(client, endpoint, &resp); err != nil {
			return err
		}
		for _, s := range resp.Spaces {
			fmt.Printf("%s\t%s\t%s\n", s.Name, s.SpaceType, s.DisplayName)
		}
		if resp.NextPageToken == "" {
			return nil
		}
		pageToken = resp.NextPageToken
	}
}

func getJSON(client *http.Client, endpoint string, v any) error {
	resp, err := client.Get(endpoint)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("GET %s: %s: %s", endpoint, resp.Status, body)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func writeOutput(msgs []message, path, format string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	switch format {
	case "jsonl":
		enc := json.NewEncoder(f)
		for _, m := range msgs {
			if err := enc.Encode(m); err != nil {
				return err
			}
		}
	case "md":
		for _, m := range msgs {
			fmt.Fprintf(f, "**%s** (%s):\n%s\n\n---\n\n", m.Sender.DisplayName, m.CreateTime, m.Text)
		}
	default:
		return fmt.Errorf("unknown format %q", format)
	}
	return nil
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
