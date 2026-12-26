# The pipeline contract

What a module has to do to work in a pipeline. The types are in `src/cryptocli/message.go`, the wiring in `src/cryptocli/pipeline.go`. `src/cryptocli/upper.go` is a short module that follows it.

## The ring

`Pipeline.Init` gives each module an `in` and an `out`, both `chan *Message`: a module's `out` is the next one's `in`. `main` relays the last `out` to the first `in`, so the pipeline is a ring. This is how `stdin -- tcp-server -- stdout` works, and how `tcp-server -- tcp` sends the answer back.

`Init` checks the flags, returns an error if they are wrong, starts a goroutine and returns. It must not block.

## Streams

One stream is one flow of bytes, a TCP connection for example. To open one, the sender:

1. calls `NewMessageChannel()` and sends its `Callback` in a `MessageTypeChannel` message;
2. calls `Start(metadata)` once. `nil` is fine;
3. sends the data on `Channel`;
4. closes `Channel`. Only the sender does.

The receiver calls the callback, which blocks until `Start`, and gets the metadata and the channel to read.

- **Always `Start`, even when there is nothing to send.** Otherwise the next module waits forever.
- **Always read the input until it is closed.** On an error, close your own output and call `DrainChannel` on the input. Otherwise the previous module blocks on its next send.
- **Never touch a payload after sending it.** The next module owns it and may change it in place.
- **Metadata goes one module far.** A module that calls `Start(nil)` hides what it received.

## Opening the output

Most modules open their first output stream in `Init`, before they receive anything, then one more for each extra input stream. Outputs are in the same order as inputs.

Server modules (`tcp-server`, `tls`, `http-server`, `websocket-server`) open one per connection instead, and pair it with the next input stream.

With `--multi-streams`, streams run at the same time. The loop keeps the current output in `mc` and reassigns it for the next stream, so a goroutine needs its own copy: pass it as an argument or write `mc := mc`. Go 1.22 loop variables do not help, `mc` is declared outside of the loop.

## Terminating

- **Without `--multi-streams`**, a module handles one stream, waits for it, sends `MessageTypeTerminate` and leaves its loop.
- **With `--multi-streams`**, it keeps going until it receives `MessageTypeTerminate`, waits for its streams, then passes the message on.

Either way it ends with `<- in` then `close(out)`: one last message, or the closing of `in`, says that the previous module is done.

## Adding a module

1. Copy the closest module and register it in its `init()` with `MODULELIST.Register`.
2. Follow the rules above. Add its pipeline to `TestTransforms`, `TestMultiStreams` and `TestNoStream` in `pipeline_test.go`.
3. If it sends metadata, add it to the README's "Metadata Modules", and regenerate the README's usage (see `CLAUDE.md`).
