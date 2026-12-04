#!/usr/bin/env python3
"""Genera examples/snapshots: 12 perfiles debug=2 de un servicio ficticio.

- `(*Client).watch` fuga: cada snapshot suma 2 goroutines bloqueadas en un
  canal que nadie cierra.
- `(*Server).handle` es una ráfaga: 40 goroutines en los snapshots 3 a 5.
- `(*Pool).worker` se llena hasta 8 y se queda ahí.
Es determinista: no usa azar.
"""
import os

OUT = os.path.join(os.path.dirname(__file__), "..", "examples", "snapshots")


def block(gid, state, frames, creator):
    lines = [f"goroutine {gid} [{state}]:"]
    for fn, loc in frames:
        lines += [fn, f"\t{loc} +0x1d"]
    lines += [f"created by {creator} in goroutine 1", "\t/src/shop/main.go:40 +0x55"]
    return "\n".join(lines)


def snapshot(i):
    blocks = [block(1, "running", [("main.main()", "/src/shop/main.go:52")], "runtime.main")]
    gid = 100
    for _ in range(3 + 2 * i):
        gid += 1
        blocks.append(block(gid, "chan receive, 2 minutes", [
            ("runtime.gopark(0x0?, 0x0?, 0x0?, 0x0?, 0x0?)", "/usr/local/go/src/runtime/proc.go:435"),
            ("runtime.chanrecv1(0xc000120000?, 0x0?)", "/usr/local/go/src/runtime/chan.go:506"),
            ("example.com/shop/internal/client.(*Client).watch.func1()", "/src/shop/internal/client/client.go:88"),
        ], "example.com/shop/internal/client.(*Client).Watch"))
    for _ in range(40 if 3 <= i <= 5 else 1):
        gid += 1
        blocks.append(block(gid, "IO wait", [
            ("internal/poll.runtime_pollWait(0x7f0000000000, 0x72)", "/usr/local/go/src/runtime/netpoll.go:351"),
            ("example.com/shop/internal/server.(*Server).handle(0xc000010000, {0x9a1f00, 0xc000140000})", "/src/shop/internal/server/server.go:61"),
        ], "example.com/shop/internal/server.(*Server).Serve"))
    for _ in range(min(i + 1, 8)):
        gid += 1
        blocks.append(block(gid, "select", [
            ("example.com/shop/internal/pool.(*Pool).worker(0xc000020000)", "/src/shop/internal/pool/pool.go:30"),
        ], "example.com/shop/internal/pool.New"))
    return "\n\n".join(blocks) + "\n"


def main():
    os.makedirs(OUT, exist_ok=True)
    for i in range(12):
        with open(os.path.join(OUT, f"snap-{i:02d}.txt"), "w", encoding="utf-8") as f:
            f.write(snapshot(i))


if __name__ == "__main__":
    main()
