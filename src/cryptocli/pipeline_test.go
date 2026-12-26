package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const testTimeout = 20 * time.Second

// The test binary doubles as cryptocli itself, for what only main() does.
func TestMain(m *testing.M) {
	if os.Getenv("CRYPTOCLI_RUN_MAIN") != "" {
		main()
		return
	}

	os.Exit(m.Run())
}

type stream struct {
	metadata map[string]interface{}
	chunks   []string
}

// runStreams sends every stream through the pipeline and returns the outputs
// in the same order. No stream carries data until all of them are open, so
// anything the streams share by mistake shows up every time.
func runStreams(t *testing.T, pipe string, streams ...stream) []string {
	t.Helper()

	in, out, _, err := InitPipeline(pipe, &GlobalFlags{
		MultiStreams:         len(streams) > 1,
		MaxConcurrentStreams: len(streams),
	})
	if err != nil {
		t.Fatal(err)
	}

	mcs := make([]*MessageChannel, len(streams))
	for i := range streams {
		mcs[i] = NewMessageChannel()
	}

	go func() {
		for _, mc := range mcs {
			out <- &Message{Type: MessageTypeChannel, Interface: mc.Callback}
		}
		out <- &Message{Type: MessageTypeTerminate}
		close(out)
	}()

	outputs := make([]string, len(streams))
	done := make(chan struct{})

	go func() {
		defer close(done)

		cbs := make([]MessageChannelFunc, 0)
		for len(cbs) < len(streams) {
			cbs = append(cbs, (<-in).Interface.(MessageChannelFunc))
		}

		wg := &sync.WaitGroup{}
		wg.Add(len(streams))
		for i := range streams {
			go func(s stream, mc *MessageChannel) {
				defer wg.Done()

				mc.Start(s.metadata)
				for _, chunk := range s.chunks {
					mc.Channel <- []byte(chunk)
				}
				close(mc.Channel)
			}(streams[i], mcs[i])
		}

		for i, cb := range cbs {
			_, inc := cb()
			for payload := range inc {
				outputs[i] += string(payload)

				// The receiver may change what it gets: a module that still
				// uses it gives a wrong output, or a race.
				for j := range payload {
					payload[j] = 0
				}
			}
		}

		for range in {
		}

		// Even a module that stops early has to read its whole input
		wg.Wait()
	}()

	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatalf("pipeline %q did not finish", pipe)
	}

	return outputs
}

func run(t *testing.T, pipe string, chunks ...string) string {
	t.Helper()

	return runStreams(t, pipe, stream{chunks: chunks})[0]
}

func tempFile(t *testing.T, name, content string) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	return p
}

func freeAddr(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	return l.Addr().String()
}

func TestTransforms(t *testing.T) {
	t.Setenv("CRYPTOCLI_TEST", "secret")
	long := strings.Repeat("a", 100000)

	tests := []struct {
		pipe   string
		chunks []string
		want   string
	}{
		{"upper", []string{"aZ1"}, "AZ1"},
		{"lower", []string{"aZ1"}, "az1"},
		{"null", []string{"abc"}, ""},
		{"env --var CRYPTOCLI_TEST", nil, "secret"},
		{"fork cat", []string{"a", "b"}, "ab"},
		{"hex --encode", []string{"abc"}, "616263"},
		{"hex --decode", []string{"616", "263"}, "abc"},
		{"base64 --encode", []string{"ab", "cd"}, "YWJjZA=="},
		{"base64 --decode", []string{"YWJj", "ZA=="}, "abcd"},
		{"dgst --algo sha256 -- hex --encode", []string{"a", "bc"}, fmt.Sprintf("%x", sha256.Sum256([]byte("abc")))},
		{"gzip -- gunzip", []string{"ab", "cd"}, "abcd"},
		{"tee --pipe null", []string{"abc"}, "abc"},

		{"byte --message-size 2 --append |", []string{"abc", "de"}, "ab|cd|e|"},
		{"byte --delimiter , --append |", []string{"a,", "b,"}, "a,|b,|"},
		{"byte --delimiter , --append |", []string{"a,b"}, "a,|b|"},
		{"byte --delimiter , --append |", []string{"a\nb,c,"}, "a\nb,|c,|"},
		{"byte --delimiter , --append |", []string{long + ",b"}, long + ",|b|"},
		{"byte --delimiter , --max-messages 1", []string{"a,b,c,"}, "a,"},
		{"byte --delimiter , --skip-messages 1", []string{"a,b,c,"}, "b,c,"},
		{"byte --delimiter , --skip-messages 1 --max-messages 1", []string{"a,b,c,"}, "b,"},
		{"byte --delimiter , --skip-messages 2 --max-messages 1", []string{"a,b,c,"}, "c,"},
	}

	for _, test := range tests {
		t.Run(test.pipe, func(t *testing.T) {
			if got := run(t, test.pipe, test.chunks...); got != test.want {
				t.Errorf("sent %q, got %q, want %q", test.chunks, got, test.want)
			}
		})
	}
}

// A piece has to come out as soon as its delimiter is there.
func TestByteLive(t *testing.T) {
	addr := freeAddr(t)

	in, out, _, err := InitPipeline("tcp-server --listen "+addr+" -- byte --delimiter ,", &GlobalFlags{MaxConcurrentStreams: 1})
	if err != nil {
		t.Fatal(err)
	}
	go RelayMessages(in, out)

	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(testTimeout / 10))

	for _, want := range []string{"a,", strings.Repeat("b", 100000) + ",", "c,"} {
		fmt.Fprint(conn, want)

		got := make([]byte, len(want))
		if n, err := io.ReadFull(conn, got); err != nil || string(got) != want {
			t.Fatalf("%d bytes sent, %d received: %v", len(want), n, err)
		}
	}
}

// Outputs have to match their own input when many streams are open at once.
func TestMultiStreams(t *testing.T) {
	dir := t.TempDir()
	streams := make([]stream, 20)
	want := make([]string, len(streams))

	for i := range streams {
		want[i] = fmt.Sprintf("content %d", i)
		name := fmt.Sprintf("file%d", i)

		if err := os.WriteFile(filepath.Join(dir, name), []byte(want[i]), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CRYPTOCLI_"+name, want[i])

		streams[i] = stream{
			metadata: map[string]interface{}{"name": name},
			chunks:   []string{want[i]},
		}
	}

	pipes := []string{
		"upper -- lower",
		"hex --encode -- hex --decode",
		"base64 --encode -- base64 --decode",
		"gzip -- gunzip",
		"byte --message-size 1",
		"fork cat",
		"env --var CRYPTOCLI_{{.name}}",
		fmt.Sprintf("read-file --path %s/{{.name}}", dir),
	}

	for _, pipe := range pipes {
		t.Run(pipe, func(t *testing.T) {
			for i, got := range runStreams(t, pipe, streams...) {
				if got != want[i] {
					t.Errorf("stream %d: got %q, want %q", i, got, want[i])
				}
			}
		})
	}

	t.Run("dgst", func(t *testing.T) {
		for i, got := range runStreams(t, "dgst --algo sha256", streams...) {
			if digest := sha256.Sum256([]byte(want[i])); got != string(digest[:]) {
				t.Errorf("stream %d: wrong digest", i)
			}
		}
	})

	t.Run("null", func(t *testing.T) {
		for i, got := range runStreams(t, "null", streams...) {
			if got != "" {
				t.Errorf("stream %d: got %q, want nothing", i, got)
			}
		}
	})
}

// A module terminated before any stream still has to start the one it opened,
// or the next module waits for it forever.
func TestNoStream(t *testing.T) {
	t.Setenv("CRYPTOCLI_TEST", "password")

	for _, pipe := range []string{
		`aes-gcm --encrypt --password-in "env --var CRYPTOCLI_TEST"`, "base64 --encode", "byte", "dgst --algo sha256",
		"env --var A", "fork cat", "gunzip", "gzip", "hex --encode", "http --url http://a", "lower",
		"null", "read-file --path a", "stdout", "tcp --addr a:1", "unzip --pattern a", "upper",
		"websocket --url ws://a", "write-file --path a",
	} {
		in, out, _, err := InitPipeline(pipe, &GlobalFlags{MultiStreams: true, MaxConcurrentStreams: 1})
		if err != nil {
			t.Fatalf("%q: %v", pipe, err)
		}

		go func() {
			out <- &Message{Type: MessageTypeTerminate}
			close(out)
		}()

		done := make(chan struct{})
		go func() {
			defer close(done)

			_, inc := (<-in).Interface.(MessageChannelFunc)()
			DrainChannel(inc, nil)
			for range in {
			}
		}()

		select {
		case <-done:
		case <-time.After(testTimeout / 10):
			t.Errorf("%q did not finish", pipe)
		}
	}
}

func TestGzipIsComplete(t *testing.T) {
	for _, chunks := range [][]string{{"ab", "cd"}, nil} {
		reader, err := gzip.NewReader(strings.NewReader(run(t, "gzip", chunks...)))
		if err != nil {
			t.Fatalf("%q: %v", chunks, err)
		}

		// ReadAll fails when the trailer is missing
		got, err := io.ReadAll(reader)
		if err != nil || string(got) != strings.Join(chunks, "") {
			t.Errorf("%q: got %q, %v", chunks, got, err)
		}
	}
}

// More data than a reader buffers has to follow what cannot be decoded.
func TestInvalidInput(t *testing.T) {
	junk := strings.Repeat("!", 100000)

	for _, pipe := range []string{"base64 --decode", "gunzip", "hex --decode"} {
		if got := run(t, pipe, junk, junk); got != "" {
			t.Errorf("%q: got %q, want nothing", pipe, got)
		}
	}

	if got := run(t, "gunzip", run(t, "gzip", "abc"), junk, junk); got != "abc" {
		t.Errorf("gunzip: got %q, want %q", got, "abc")
	}
}

func TestAESGCM(t *testing.T) {
	t.Setenv("CRYPTOCLI_TEST", "password")

	const plain = "some data"
	const password = ` --password-in "env --var CRYPTOCLI_TEST"`

	encrypt := func(flags string) string { return run(t, "aes-gcm --encrypt"+flags+password, plain) }
	decrypt := func(flags, data string) string { return run(t, "aes-gcm --decrypt"+flags+password, data) }

	encrypted := encrypt("")

	// salt, nonce, length, data, tag: the format in aesGCM.go
	if want := 12 + 8 + 4 + len(plain) + 16; len(encrypted) != want {
		t.Errorf("%d bytes, want %d", len(encrypted), want)
	}

	if got := decrypt("", encrypted); got != plain {
		t.Errorf("got %q, want %q", got, plain)
	}

	if got := decrypt(" --256", encrypted); got != "" {
		t.Errorf("--256 decrypted what a 128 bits key encrypted: %q", got)
	}

	tampered := []byte(encrypted)
	tampered[len(tampered)-1] ^= 1
	if got := decrypt("", string(tampered)); got != "" {
		t.Errorf("tampered data decrypted to %q", got)
	}

	if got := decrypt(" --256", encrypt(" --128=false --256")); got != plain {
		t.Errorf("256 bits: got %q, want %q", got, plain)
	}
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// The buffer grows with full reads and goes back to its minimum, not below.
func TestReadBytesStepBuffer(t *testing.T) {
	const min = 2 << ReaderMinPowerSize
	reads, largest, last := 0, 0, 0

	ReadBytesStep(readerFunc(func(p []byte) (int, error) {
		reads++
		switch {
		case reads > 100:
			return 0, io.EOF
		case reads > 20 && reads <= 25:
			return len(p), nil
		}
		return 1, nil
	}), func(payload []byte) bool {
		last = cap(payload)
		if last < min {
			t.Errorf("read %d: the buffer went down to %d bytes", reads, last)
		}
		if last > largest {
			largest = last
		}
		return true
	})

	if largest <= min || last != min {
		t.Errorf("the buffer went up to %d bytes then down to %d, want more than %d then %d", largest, last, min, min)
	}
}

func TestReadLine(t *testing.T) {
	tests := []struct {
		chunks []string
		want   []string
	}{
		{[]string{"one\ntwo\nthree\n"}, []string{"one", "two", "three"}},
		{[]string{"on", "e\ntw", "o\n"}, []string{"one", "two"}},
		{[]string{"\n\none"}, []string{"", "", "one"}},
		{nil, nil},
	}

	for _, test := range tests {
		c := make(chan []byte, len(test.chunks))
		for _, chunk := range test.chunks {
			c <- []byte(chunk)
		}
		close(c)

		reader := NewChannelReader(c)
		for _, want := range test.want {
			if got, err := reader.ReadLine(); err != nil || string(got) != want {
				t.Fatalf("%q: got %q, %v, want %q", test.chunks, got, err, want)
			}
		}

		if got, err := reader.ReadLine(); err != io.EOF {
			t.Errorf("%q: got %q, %v, want EOF", test.chunks, got, err)
		}
	}
}

func TestPwn(t *testing.T) {
	js := tempFile(t, "test.js", `
		function start(metadata) {
			var line
			while ((line = readline()) !== undefined) {
				write(regexp("[0-9]", line, "") + ";")
			}
			write(readFromPipe("env --var CRYPTOCLI_TEST"))
		}
	`)
	t.Setenv("CRYPTOCLI_TEST", "end")

	pipe := fmt.Sprintf(`pwn --file-pipe "read-file --path %s"`, js)
	if got, want := run(t, pipe, "a1\nb2\nc3"), "a;b;c;end"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPwnStopsEarly(t *testing.T) {
	js := tempFile(t, "test.js", `function start() { write("done") }`)

	pipe := fmt.Sprintf(`pwn --file-pipe "read-file --path %s"`, js)
	if got := run(t, pipe, "a", "b", "c"); got != "done" {
		t.Errorf("got %q, want %q", got, "done")
	}
}

func TestHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		fmt.Fprint(w, "ok")
	}))
	defer server.Close()

	tests := []struct{ pipe, want string }{
		{"http --url " + server.URL, "ok"},
		{"http --url " + server.URL + "/redirect", ""},
		{"http --max-redirects 1 --url " + server.URL + "/redirect", "ok"},
		{"http --show-server-headers --url http://" + freeAddr(t), ""},
	}

	for _, test := range tests {
		if got := run(t, test.pipe); got != test.want {
			t.Errorf("%q: got %q, want %q", test.pipe, got, test.want)
		}
	}
}

// openServer starts a server module and returns the metadata of the first
// connection, which dial has to open. The server stays up until dial returns.
func openServer(t *testing.T, pipe string, dial func()) map[string]interface{} {
	t.Helper()

	in, out, _, err := InitPipeline(pipe, &GlobalFlags{MaxConcurrentStreams: 1})
	if err != nil {
		t.Fatal(err)
	}

	mc := NewMessageChannel()
	mc.Start(nil)
	out <- &Message{Type: MessageTypeChannel, Interface: mc.Callback}
	defer close(mc.Channel)

	dialed := make(chan struct{})
	go func() {
		defer close(dialed)
		dial()
	}()

	metadatac := make(chan map[string]interface{}, 1)
	go func() {
		metadata, inc := (<-in).Interface.(MessageChannelFunc)()
		metadatac <- metadata
		DrainChannel(inc, nil)
	}()

	select {
	case metadata := <-metadatac:
		<-dialed
		return metadata
	case <-time.After(testTimeout):
		t.Fatalf("%q: no connection", pipe)
	}

	return nil
}

func TestServerMetadata(t *testing.T) {
	for _, module := range []string{"tcp-server --tls", "tls --decrypt true"} {
		addr := freeAddr(t)
		client := make(chan string, 1)

		metadata := openServer(t, module+" --listen "+addr, func() {
			conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
			if err != nil {
				client <- err.Error()
				return
			}
			client <- conn.LocalAddr().String()
			conn.Close()
		})

		if got := metadata["local-addr"]; got != addr {
			t.Errorf("%s: local-addr is %v, want %v", module, got, addr)
		}
		if got, want := metadata["remote-addr"], <-client; got != want {
			t.Errorf("%s: remote-addr is %v, want %v", module, got, want)
		}
	}

	addr := freeAddr(t)
	metadata := openServer(t, "websocket-server --addr "+addr, func() {
		conn, _, err := websocket.DefaultDialer.Dial("ws://"+addr, nil)
		if err == nil {
			conn.Close()
		}
	})
	if _, ok := metadata["remote-addr"].(string); !ok {
		t.Errorf("websocket-server: remote-addr is a %T, want a string", metadata["remote-addr"])
	}
}

// A connection still waits for its input stream when the server is terminated.
func TestServerTerminated(t *testing.T) {
	dials := map[string]func(addr string){
		"tcp-server --listen ": func(addr string) { net.Dial("tcp", addr) },
		"tls --listen ":        func(addr string) { net.Dial("tcp", addr) },
		"http-server --addr ":  func(addr string) { http.Get("http://" + addr) },
		"websocket-server --addr ": func(addr string) {
			websocket.DefaultDialer.Dial("ws://"+addr, nil)
		},
	}

	for module, dial := range dials {
		addr := freeAddr(t)

		in, out, _, err := InitPipeline(module+addr, &GlobalFlags{MultiStreams: true, MaxConcurrentStreams: 1})
		if err != nil {
			t.Fatal(err)
		}
		go dial(addr)

		done := make(chan struct{})
		go func() {
			defer close(done)

			cb := (<-in).Interface.(MessageChannelFunc)
			out <- &Message{Type: MessageTypeTerminate}
			close(out)

			_, inc := cb()
			DrainChannel(inc, nil)
		}()

		select {
		case <-done:
		case <-time.After(testTimeout / 10):
			t.Errorf("%q did not finish", module)
		}
	}
}

func TestTLSInvalidClient(t *testing.T) {
	addr := freeAddr(t)

	metadata := openServer(t, "tls --listen "+addr, func() {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			return
		}
		defer conn.Close()

		fmt.Fprint(conn, "GET / HTTP/1.1\r\n\r\n")
		io.Copy(io.Discard, conn)
	})
	if len(metadata) != 0 {
		t.Errorf("got %v, want no metadata", metadata)
	}
}

// pwn's readFromPipe goes through ReadAllPipeline.
func TestReadAllPipelineServer(t *testing.T) {
	addr := freeAddr(t)
	got := make(chan string, 1)

	go func() {
		data, err := ReadAllPipeline("tcp-server --listen " + addr)
		if err != nil {
			got <- err.Error()
			return
		}
		got <- string(data)
	}()

	conn, err := net.Dial("tcp", addr)
	for start := time.Now(); err != nil; conn, err = net.Dial("tcp", addr) {
		if time.Since(start) > testTimeout {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	fmt.Fprint(conn, "hello")
	conn.Close()

	select {
	case data := <-got:
		if data != "hello" {
			t.Errorf("got %q, want %q", data, "hello")
		}
	case <-time.After(testTimeout):
		t.Fatal("nothing was read")
	}
}

// The fake server answers a bulk request with its first action, and a search
// with the name of the index as the number of hits.
func TestElasticsearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Path == "/_bulk" {
			action, _, _ := bufio.NewReader(r.Body).ReadLine()
			fmt.Fprintf(w, `{"items": [%s]}`, action)
			return
		}

		index := strings.Split(r.URL.Path, "/")[1]
		if index == "" {
			index = "0"
		}
		fmt.Fprintf(w, `{"hits": {"total": {"value": %s}, "hits": [{"_id": "%s"}]}}`, index, index)
	}))
	defer server.Close()

	streams := make([]stream, 20)
	for i := range streams {
		streams[i] = stream{
			metadata: map[string]interface{}{"name": i + 1},
			chunks:   []string{`{"_id": "1", "_source": {}}`},
		}
	}

	tests := []struct{ pipe, want string }{
		{"write-elasticsearch --index {{.name}}", `{"index":{"_index":"%d","_id":"1"}}`},
		{"write-elasticsearch --create --index {{.name}}", `{"create":{"_index":"%d","_id":"1"}}`},
		{"query-elasticsearch --count-only --index {{.name}}", "%d\n"},
		{"query-elasticsearch --size 1 --index {{.name}}", `{"_id":"%d","_seq_no":null,"_primary_term":null}` + "\n"},
	}

	for _, test := range tests {
		for i, got := range runStreams(t, test.pipe+" --server "+server.URL, streams...) {
			if want := fmt.Sprintf(test.want, i+1); got != want {
				t.Errorf("%q, stream %d: got %q, want %q", test.pipe, i, got, want)
			}
		}
	}

	got := run(t, "write-elasticsearch --index a --server "+server.URL, `{"user": "bob"}`, `{"_id": "1", "_source": {}}`)
	if want := `{"index":{"_index":"a","_id":"1"}}`; got != want {
		t.Errorf("a document without a _source, then a good one: got %q, want %q", got, want)
	}
}

func TestStd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "--std", "--", "upper")
	cmd.Env = append(os.Environ(), "CRYPTOCLI_RUN_MAIN=1")
	cmd.Stdin = strings.NewReader("abc")

	got, err := cmd.Output()
	if err != nil || string(got) != "ABC" {
		t.Errorf("got %q, %v, want %q", got, err, "ABC")
	}
}
