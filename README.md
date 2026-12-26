[![Docker Automated build](https://img.shields.io/docker/automated/tehmoon/cryptocli)](https://hub.docker.com/r/tehmoon/cryptocli)
[![GitHub stars](https://img.shields.io/github/stars/tehmoon/cryptocli?style=social)](https://github.com/tehmoon/cryptocli/stargazers)
[![GitHub Release Date](https://img.shields.io/github/release-date/tehmoon/cryptocli)](https://github.com/tehmoon/cryptocli/releases/tag/latest)
[![GitHub last commit](https://img.shields.io/github/last-commit/tehmoon/cryptocli)](https://github.com/tehmoon/cryptocli/commits/master)
[![GitHub issues](https://img.shields.io/github/issues/tehmoon/cryptocli)](https://github.com/tehmoon/cryptocli/issues)
[![Twitter Follow](https://img.shields.io/twitter/follow/moonbocal?style=social)](https://twitter.com/moonbocal)

# Cryptocli v3

IT IS BACK WITH A NEW POWERFUL DESIGN!!!

Cryptocli is the ultimate tool to data manipulation and transfer between protocols and data format.

It is often really annoying to have to use some tools on unix, other tools on windows to do simple things.

This drastically helps by setting up a pipeline where data flows from sources to sinks or gets modified.

Use cryptocli on multiple platform thanks to the pure Golang implementation of modules.

Cryptocli also support multi streams, meaning that you can now have multiple clients that will be
connected to separate pipelines.

## Features

  - Multi client support for servers
  - Module chaining with data pipeline approach
  - Feedback loop in pipeline
  - Multi OS support
  - Single executable without any dependencies
  - Lightweight Docker image

## Executables

Run it on docker:

```
docker run --rm tehmoon/cryptocli -h
```

Find executables in the [release page](https://github.com/tehmoon/cryptocli/releases). They can be older than this documentation, build from source to get everything that is described here:

```
git clone https://github.com/tehmoon/cryptocli
cd cryptocli/src/cryptocli
go build -o cryptocli .
```

## CAVEATS

- The exit status is 0 even when a module fails: a refused connection, a wrong password, a file that cannot be written. Read the logs
- The Elasticsearch modules are written for Elasticsearch 7.x
- `write-elasticsearch` reads `{"_index": "", "_id": "", "_source": {}}` documents unless `--raw` is set. `_source` is required, and `_index` when `--index` is not set
- `http` does not follow redirects unless `--max-redirects` is set
- `http-server` only answers `GET` requests, and `POST` on `/` with `--file-upload`
- `fork` runs the program with an empty environment and does not show its stderr
- `byte --delimiter` keeps everything in memory until the next delimiter. One of variable length, `,+` for example, can be cut in two
- `tcp` closes the connection as soon as its input ends, before the answer if it is late
- `tcp`, `tcp-server` and `tls` close a connection that receives nothing for `--read-timeout`, even while they send. `websocket` and `websocket-server` stop reading it
- `--connect-timeout` stops counting as soon as the previous module opens a stream, which most of them do when they start
- `aes-gcm` cannot tell when the end of the data has been cut off
- The Docker image has no CA certificates and no `/tmp`: it cannot verify a TLS server, and `unzip` does not work

## Contributing

All PR are welcome!

If you have an idea, feature request, bug, please file an issue!


## The pwn module

This super exciting module enables scripting in Go!

It does this using [otto](https://github.com/robertkrimen/otto).

You will need a `start` function that is the main loop for the module. The pipeline stops when the function terminates.

When a function that returns something returns `undefined`, it failed and the reason is in the logs. `log`, `sleep`, `writeToPipe` and `pipe` always return `undefined`.

Here's a list of builtins:

  - fromJSON (string) (object): json deserialize
  - toJSON (object) (string): json serialize. Only objects, not arrays nor strings
  - read (integer) (string): Read x bytes from input, less if the input ends
  - readline () (string): Read line from input, without the new line
  - readMessage () (string): Read the next chunk from input, whatever its size
  - write(string) (boolean): Write string to the output
  - sleep(integer): Sleep for x seconds
  - log(string): Log the string to stderr
  - readFromPipe(string) (string): The first argument is the pipeline definition. It returns a string that is all the data from that pipeline.
  - writeToPipe(string, string): The first argument is the pipeline definition, the second is the string to be written to that pipeline.
  - pipe(string, string, object): Start a new pipeline. The first argument is the pipeline definition. The second argument is the name of the callback that will be executed. In that callback, all attempt to read and write will do this on the new pipeline, not the parent. If the callback is omited, the pipe will patch the pipeline to the current pipeline, blocking execution until done. Note that after that, the pipeline will be empty and no read/write can be done. The third argument is optional and sets the options of the new pipeline: `{"multi-streams": true, "max-concurrent-streams": 10}`
  - regexp(string, string, string) (string): Use the go regexp package to perform regular expression and replace. The first parameter is the regexp. The second one is the string to read from, and the third one is the replace string. It returns a string that is the result of the replace.

### Example:

```
var user_id = ""
var url = ""

function start(metadata) {
  // Write to stdout
  writeToPipe("stdout", "What's your name: ")

  // Read the response from stdin and remove any new line.
  user_id = readFromPipe("stdin -- byte --max-messages 1")
  user_id = regexp("\n", user_id, "")
  
  // Start tcp server and pivot to the function name callback
  pipe("tcp-server --read-timeout 10h --listen :8080", "callback")

  // When callback is done executing, let me know what was the website
  log("visited " + url)
}

function callback(metadata) {
  // Display some metadata from the pipe() function
  log("metadata: " + toJSON(metadata))

  // Write to the tcp connection
  write(user_id + " wants to know what website you want to visit: ")

  // Read line from tcp connection, this will be the url to user
  url = readline()
  if (url === undefined) {
    return
  }

  // Start the http module to query the desired website
  var content = readFromPipe("http --url " + url)

  // Write the content back to the tcp connection
  write(content)

  // Pivot one last time and take control of the terminal
  pipe("stdout -- stdin")
}
```

As you can see, it's pretty awesome :)

## Metadata

When modules open a stream, they can add metadata about the current state.

It's using [go templates](https://godoc.org/text/template) and you can use it with some flags as long as the previous chained module sends some metadata. For example, it is possible to add a `path` template when writing a file so you can have one file per stream.

The flags that are templates:

  - `env`: `--var`
  - `http`, `websocket`: `--url`
  - `query-elasticsearch`: `--index`, `--from`, `--to`, `--aggregation`, `--timestamp-field`
  - `read-file`, `write-file`: `--path`
  - `read-s3`, `write-s3`: `--path`, `--bucket`
  - `tcp`: `--addr`, `--tls`
  - `write-elasticsearch`: `--index`

`tls --decrypt` is a template too, but it uses the metadata of the `tls` module itself.

You cannot get metadata for other modules than the previous one.

### Metadata Examples

HTTP redirect a client to download a file name writeFile.go on the filesystem (LFI NOT SECURE)
```
cryptocli \
  -- http-server --addr :8080 --redirect-to writeFile.go \
  -- read-file --path './{{ index . "redirect-to" }}'
```

Start an HTTP server and serve static files (LFI NOT SECURE)

```
cryptocli --multi-streams \
  -- http-server --addr :8080 \
  -- read-file --path './{{ index .url }}'
```

Start an HTTP server and write files depending on remote-addr. The directory has to exist

```
cryptocli --multi-streams \
  -- null \
  -- http-server --addr :8080 \
  -- write-file --path './blah/{{ index . "remote-addr" }}.txt'
```

Same as above but for S3

```
cryptocli  --multi-streams \
  -- null \
  -- http-server --addr :8080 \
  -- write-s3 --path '/{{ index . "remote-addr" }}' --bucket '{{ index .headers.Bucket 0 }}'
```

### Metadata Modules

When the metadata has the same name as a flag that is a template, it is the template itself, not its result, except for `decrypt`.

#### tls

`decrypt` is not available in the `--decrypt` flag.

```
"local-addr": string
"remote-addr": string
"addr": string
"servername": string
"port": int
"decrypt": bool
```

#### http-server

```
"redirect-to": string
"url": string
"headers": map[string][]string
"host": string
"remote-addr": string
"request-uri": string
"addr": string
```

#### query-elasticsearch

```
"query": string
"index": string
"from": string
"to": string
"aggregation": string
"timestamp-field": string
```

#### read-file

```
"path": string
```

#### read-s3

```
"path": string
"bucket": string
```

#### tcp-server

```
"local-addr": string
"remote-addr": string
"addr": string
```

#### websocket-server

```
"url": string
"headers": map[string][]string
"host": string
"remote-addr": string
"request-uri": string
"addr": string
```

#### write-elasticsearch

```
"index": string
```

#### write-file

```
"path": string
```

#### write-s3

```
"path": string
"bucket": string
```

## Cryptocli Examples

### Alternate between tls bypass and interception

The `--decrypt` flag has a `rand` function that returns a random number from 0 to its argument, included.

```
cryptocli --multi-streams \
  -- tls \
    --decrypt '{{ gt (rand 1) 0 }}' \
    --listen :8080 \
  -- tcp \
    --tls '{{ if .decrypt }}{{.servername}}{{ end }}' \
    --addr '{{ .servername }}:443' \
    --read-timeout 15s
```

```
curl \
  https://www.google.com:8080 \
  --resolve www.google.com:8080:127.0.0.1
```

The CA certificate and key are printed in the logs. Add the certificate to the ones that curl trusts. To use the same CA next time, save both and use the `--ca-cert` and `--ca-key` arguments.

### Websocket reverse shell

target:
```
cryptocli \
  --multi-streams \
  -- fork sh \
  -- websocket-server \
    --addr :8080 \
    --read-timeout 10h
```

client:
```
cryptocli \
  -- stdin \
  -- websocket \
    --url ws://localhost:8080 \
    --read-timeout 10h \
  -- stdout
```

Tip: Add some `aes-gcm` module to make it end-to-end encrypted!

### Stdin -> tcp-server -> stdout

```
cryptocli \
  -- stdin \
  -- tcp-server \
    --listen :8080 \
  -- stdout
```

### tcp-server -> tcp-server: chain both tcp servers togethers

```
cryptocli \
  --multi-streams \
  -- tcp-server --listen :8080 \
  -- tcp-server --listen :8081
```

### http -> file: Get a webpage then uppercase ascii and send the result to a file

```
cryptocli \
  -- http --url https://www.google.com \
  -- upper \
  -- write-file \
    --path /tmp/google.com \
    --mode 0600
```

### tcp-server -> http: send a web page to every tcp client

```
cryptocli \
  --multi-streams \
  -- tcp-server \
    --listen :8081 \
  -- http \
    --url http://localhost:8080
```

### tcp-server -> tcp --tls: tcp proxy to tls

```
cryptocli \
  --multi-streams \
  -- tcp-server \
    --listen :8080 \
  -- tcp \
    --tls www.google.com \
    --addr www.google.com:443
```

```
curl \
  http://localhost:8080 \
  -HHost:\ www.google.com \
  -v
```

### tls -> tcp -> tcp-server -> http: send a web page over tls

```
cryptocli \
  -- tls \
    --decrypt "true" \
    --listen :8080 \
  -- tcp \
    --addr 'localhost:8081' \
  -- tcp-server \
    --listen :8081 \
  -- http \
    --url http://www.perdu.com
```

```
curl \
  -k \
  --http0.9 \
  https://localhost:8080
```

`--http0.9` because `http` outputs the body only, without the headers.

### http -> ( tee -> dgst -> hex -> stdout ) -> write-file

```
cryptocli \
  -- http \
    --url https://www.google.com \
  -- tee \
    --pipe "dgst --algo sha256 -- hex --encode -- stdout" \
  -- write-file \
    --path /tmp/blih
```

### stdin -> aes-gcm encrypt -> tcp-server -> aes-gcm decrypt -> stdout: setup a tcp-server with aes-gcm encryption

```
pwd=DEADBEEF ./cryptocli \
  --multi-streams \
  -- stdin \
  -- aes-gcm \
    --encrypt \
    --password-in "env --var pwd" \
  -- tcp-server \
    --listen :8080 \
  -- aes-gcm \
    --decrypt \
    --password-in "env --var pwd" \
  -- stdout
```

### stdin -> byte -> write-elasticsearch -> stdout: save each line in elasticsearch

Creates a JSON data structure like this:

```
{
  "@timestamp": "2019-06-16T13:38:01.488366-04:00",
  "message": "9\n"
}
```

This is ordered by `@timestamp`. Since elasticsearch does not have a timestamp nanosecond precision, when generating the timestamp, it'll wait one millisecond if the last generated timestamp is too close.


```
seq 1 10 | \
cryptocli \
  -- stdin \
  -- byte \
    --delimiter $'\n' \
  -- write-elasticsearch \
    --index bluh \
    --server http://localhost:9200 \
    --raw \
  -- stdout
```

### query-elasticsearch -> fork -> write-elasticsearch -> stdout: query elasticsearch for the last 15 minutes then stream and save the data to another cluster with new \_id, \_type and \_index

```
cryptocli \
  -- query-elasticsearch \
    --index beats \
    --server http://localhost:9201 \
    --query 'fields.type: "pv-logs-s3"' \
    --tail \
  -- fork jq \
    --unbuffered \
    -cr 'del(._id, ._type, ._index)' \
  -- write-elasticsearch \
    --server http://localhost:9200 \
    --index blih \
  -- stdout
```

Remove the `fork` module or change it if you want to copy the index to another cluster without any changes.

### null -> pwn: run a script

See the javascript file at the beginning of the documentation. It starts its own tcp-server.

```
cryptocli \
  -- null \
  -- pwn \
    --file-pipe "read-file --path test.js"
```

## Usage

By setting the help flags to each module:

```
cryptocli -- http -h -- tcp
```

It will stop and show the help until there are no help flags remaining.

### Cryptocli

```
Usage of ./src/cryptocli/cryptocli: [options] -- <module> [options] -- <module> [options] -- ...
      --max-concurrent-streams int   Max number of concurrent streams. Highier increase bandwidth at the cost of memory and CPU. (default 25)
      --multi-streams                Enable multi streams modules. Warning, some modules might be blocked waiting for  input data that will never come
      --std                          Read from stdin and writes to stdout instead of setting both modules
      --version                      Show version and exits
List of all modules:
	aes-gcm: AES-GCM encryption/decryption
	base64: Base64 decode or encode
	byte: Byte manipulation module
	dgst: Hash the data, outputs raw bytes
	env: Read an environment variable
	fork: Start a program and attach stdin and stdout to the pipeline
	gunzip: Gunzip de-compress
	gzip: Gzip compress
	hex: Hex encoding/decoding
	http: Makes HTTP requests
	http-server: Create an http web webserver
	lower: Lowercase all ascii characters
	null: Discard all incoming data
	pwn: Start a javascript VM to control input/output
	query-elasticsearch: Send query to elasticsearch cluster and output result in json line
	read-file: Read file from filesystem
	read-s3: Read a file from s3
	stdin: Reads from stdin
	stdout: Writes to stdout
	tcp: Connects to TCP
	tcp-server: Listens TCP and wait for a single connection to complete
	tee: Create a new one way pipeline to copy the data over
	tls: TLS Server
	unzip: Buffer the zip file to disk and read selected file patterns.
	upper: Uppercase all ascii characters
	websocket: Connect using the websocket protocol
	websocket-server: Create an http websocket server
	write-elasticsearch: Insert to elasticsearch from JSON
	write-file: Writes to a file.
	write-s3: uploads a file to s3
```

### Modules

```
Usage of module "aes-gcm":
      --128                  128 bits key (default true)
      --256                  256 bits key, takes precedence over "--128"
      --decrypt              Decrypt
      --encrypt              Encrypt
      --password-in string   Pipeline definition to set the password
```
```
Usage of module "base64":
      --decode   Base64 decode
      --encode   Base64 encode
```
```
Usage of module "byte":
      --append string       Append string to messages
      --delimiter string    Split stream into messages after each match of the regexp, which is kept. Mutually exclusive with "--message-size"
      --max-messages int    Stream x messages after skipped messages
      --message-size int    Split stream into messages of byte length. Mutually exclusive with "--delimiter" (default -1)
      --prepend string      Prepend string to messages
      --skip-messages int   Skip x messages after splitting
```
```
Usage of module "dgst":
      --algo string   Hash algorithm to use: md5, sha1, sha256, sha512, sha3_224, sha3_256, sha3_384, sha3_512, blake2s_256, blake2b_256, blake2b_384, blake2b_512, ripemd160
```
```
Usage of module "env":
      --var string   Variable to read from
```
```
Usage of module "fork":
```
```
Usage of module "gunzip":
```
```
Usage of module "gzip":
```
```
Usage of module "hex":
      --decode   Hexadecimal decode
      --encode   Hexadecimal encode
```
```
Usage of module "http":
      --data                    Read data from the stream and send it before reading the response
      --header stringArray      Set header in the form of "header: value"
      --insecure                Don't verify the tls certificate chain
      --max-redirects int       Maximum redirects
      --method string           HTTP Verb (default "GET")
      --password string         Specify the required password for basic auth
      --read-timeout duration   Time limit for the whole request, body included (default 15s)
      --show-client-headers     Show client headers in the logs
      --show-server-headers     Show server headers in the logs
      --url string              HTTP server to connect to
      --user string             Specify the required user for basic auth
```
```
Usage of module "http-server":
      --addr string                Listen on an address
      --connect-timeout duration   Max amount of time to wait for a potential connection when pipeline is closing (default 30s)
      --file-upload                Serve a HTML page on GET / and a file upload endpoint on POST /
      --header stringArray         Set header in the form of "header: value"
      --password string            Specify the required password for basic auth
      --redirect-to string         Redirect the request to where the download can begin
      --show-client-headers        Show client headers in the logs
      --show-server-headers        Show server headers in the logs
      --text                       Set headers to show the content as text/plain rather than as an attachment
      --user string                Specify the required user for basic auth
```
```
Usage of module "lower":
```
```
Usage of module "null":
```
```
Usage of module "pwn":
      --file-pipe "read-file --path test.js"   Read content of the file from a pipeline. IE: "read-file --path test.js"
```
```
Usage of module "query-elasticsearch":
      --aggregation string       Elastic Aggregation query
      --asc                      Sort by asc
      --count-only               Only displays the match number
      --from string              Elasticsearch date for gte (default "now-15m")
      --index string             Specify the elasticsearch index to query
      --query string             Elasticsearch query string query (default "*")
      --scroll-size int          Document to return between each scroll (default 500)
      --server string            Specify elasticsearch server to query (default "http://localhost:9200")
      --size int                 Overall number of results to display, does not change the scroll size
      --sort string              Sort field (default "@timestamp")
      --sort-field stringArray   Additional fields to sort on
      --tail                     Query Elasticsearch in tail -f style. Deactivate the flag "--to"
      --tail-interval duration   Time to wait before querying elasticsearch again when using "--tail" (default 1s)
      --tail-max duration        Maximum time to wait before exiting the "--tail" loop (default 2562047h47m16.854775807s)
      --timestamp-field string   Timestamp field (default "@timestamp")
      --to string                Elasticsearch date for lt. Has not effect when "--tail" is used (default "now")
```
```
Usage of module "read-file":
      --path string   File's path using templates
```
```
Usage of module "read-s3":
      --bucket string   Specify the bucket name using metadata
      --path string     Object path using metadata
```
```
Usage of module "stdin":
```
```
Usage of module "stdout":
```
```
Usage of module "tcp":
      --addr string             Tcp address to connect to
      --insecure                Don't verify the certificate chain. Uses TLS even without "--tls"
      --read-timeout duration   Read timeout for the tcp connection (default 3s)
      --tls string              Use TLS with servername in client hello
```
```
Usage of module "tcp-server":
      --connect-timeout duration   Max amount of time to wait for a potential connection when pipeline is closing (default 30s)
      --listen string              Listen on addr:port. If port is 0, random port will be assigned
      --read-timeout duration      Amout of time to wait reading from the connection (default 15s)
      --tls                        Create a random certificate and use it as a tls server
```
```
Usage of module "tee":
      --pipe string   Pipeline definition
```
```
Usage of module "tls":
      --ca-cert string             Specify the certificate file for the CA
      --ca-key string              Specify the key file for the CA
      --connect-timeout duration   Max amount of time to wait for a potential connection when pipeline is closing (default 30s)
      --decrypt string             TLS intercept the handshake and replace with own CA to decrypt the traffic. Use template, return boolean false or true. (default "false")
      --listen string              Listen on addr:port. If port is 0, random port will be assigned
      --read-timeout duration      Amout of time to wait reading from the connection (default 15s)
```
```
Usage of module "unzip":
      --pattern stringArray   Read the file each time it matches a pattern. (default [.*])
```
```
Usage of module "upper":
```
```
Usage of module "websocket":
      --close-timeout duration   Timeout to wait for after sending the closure message (default 15s)
      --header stringArray       Set header in the form of "header: value"
      --insecure                 Don't verify the tls certificate chain
      --ping-interval duration   Interval of time between ping websocket messages (default 30s)
      --read-timeout duration    Read timeout for the websocket connection (default 15s)
      --show-client-headers      Show client headers in the logs
      --show-server-headers      Show server headers in the logs
      --text                     Set the websocket message's metadata to text
      --url string               Websocket server to connect to
```
```
Usage of module "websocket-server":
      --addr string                     Listen on an address
      --close-timeout duration          Timeout to wait for after sending the closure message (default 15s)
      --connect-timeout duration        Max amount of time to wait for a potential connection when pipeline is closing (default 30s)
      --header stringArray              Set header in the form of "header: value"
      --read-headers-timeout duration   Set the amount of time allowed to read request headers. (default 15s)
      --read-timeout duration           Read timeout for the websocket connection (default 15s)
      --show-client-headers             Show client headers in the logs
      --show-server-headers             Show server headers in the logs
      --text                            Set the websocket message's metadata to text
```
```
Usage of module "write-elasticsearch":
      --bulk-actions int          Max bulk actions when indexing (default 500)
      --bulk-size int             Max bulk size in bytes when indexing (default 10485760)
      --create                    Fail if the document ID already exists
      --flush-interval duration   Max interval duration between two bulk requests (default 5s)
      --index string              Default index to write to. Uses "_index" if found in input
      --raw                       Save each message as a string in the "message" field with a "@timestamp", automatically generating ids. Expects "--index" to be present
      --server string             Specify elasticsearch server to query (default "http://localhost:9200")
```
```
Usage of module "write-file":
      --append        Append data instead of truncating when writting
      --mode uint32   Set file's mode if created when writting, octal needs a leading 0 (default 416)
      --path string   Metadata template for file path
```
```
Usage of module "write-s3":
      --bucket string   Specify the bucket name using metadata
      --path string     Object path using metadata
```

## Design

### Pipeline

Cryptocli passes data through step in a pipeline fashion. What a module has to do is in [specs/pipeline.md](specs/pipeline.md).

The main building block is a `pipeline`. It has a `in` and a `out`.

Data flows from `in` and loops back from `out`.

```
+------------------------+
|                        |
|    +--------------+    |
|    |              |    |
+--> |   Pipeline   +----+
  in |              | out
     +--------------+

```

Inside of the pipeline, there are modules.

Modules are what handles data.

Each Module's `out` is patched to the next Module's `in`.

```
        +------------+          +------------+
        |            |          |            |
+-----> |   Module   +--------> |   Module   +---->
     in |            | out   in |            | out
        +------------+          +------------+

```

Below is an example of how a module looks like.

Let's grab `tcp-server` for example. It listens on a `addr:port`, then accepts connections.

`tcp-server` will accept only one connection, unless `--multi-streams` is set. Data that comes from `in` will get written to the socket, then data that are read from the socket will get written to `out`.

```
    +----------------+
    |                |
    |   tcp-server   |
    |                |
+--------+     +---------->
 in |    |     |     | out
    |    |     |     |
    |    |     |     |
    |    v     +     |
    | write   read   |
    |     socket     |
    |                |
    +----------------+
```
