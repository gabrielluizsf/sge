// The layer that gives the runtime Deno's API on Node.js, where no Go
// program reaches it: run with node --test.
import { spawn } from "node:child_process";
import { test } from "node:test";
import assert from "node:assert/strict";
import "../../runtime/rt/host.ts";
import { listenUnixgram } from "../../runtime/rt/net.ts";

const host = new URL("../../runtime/rt/host.ts", import.meta.url).href;
const D: any = (globalThis as any).Deno;

// child runs script on a Node of its own, with host installed, writing
// input to it late enough that it has to wait for it. With pipe, its
// standard input is a pipe made by the shell, which /dev/stdin opens, not
// the socket Node gives a child.
function child(script: string, input: string, pipe = false): Promise<{ code: number | null; out: Uint8Array; err: string }> {
  const source = `await import(${JSON.stringify(host)});\n${script}`;
  const args = ["--no-warnings", "--input-type=module", "-e", source];
  const p = pipe
    ? spawn("sh", ["-c", 'cat | "$0" "$@"', process.execPath, ...args])
    : spawn(process.execPath, args);
  const out: Uint8Array[] = [];
  let err = "";
  p.stderr.on("data", (b) => (err += b));
  setTimeout(() => p.stdin.end(input), 200);
  // Read late, so a large write fills the pipe first; the listener is there
  // from the start, or a child that ends sooner would have its output lost.
  p.stdout.on("data", (b) => out.push(b));
  p.stdout.pause();
  setTimeout(() => p.stdout.resume(), 400);
  return new Promise((done) => p.on("close", (code) => done({ code, out: Buffer.concat(out), err })));
}

test("a read of stdin waits when Node has made it non-blocking", async () => {
  const r = await child(
    `process.stdin.pause();
     const b = new Uint8Array(16);
     const n = Deno.stdin.readSync(b);
     Deno.stdout.writeSync(b.subarray(0, n));`,
    "late",
  );
  assert.equal(r.code, 0, r.err);
  assert.equal(String(r.out), "late");
});

test("a write to stdout waits when Node has made it non-blocking", async () => {
  const r = await child(
    `process.stdout;
     const b = new Uint8Array(4 << 20).fill(97);
     for (let n = 0; n < b.length;) n += Deno.stdout.writeSync(b.subarray(n));`,
    "",
  );
  assert.equal(r.code, 0, r.err);
  assert.equal(r.out.length, 4 << 20);
});

test("a file that cannot seek is read where it is", async () => {
  const r = await child(
    `const f = Deno.openSync("/dev/stdin", { read: true });
     const b = new Uint8Array(16);
     const n = f.readSync(b);
     Deno.stdout.writeSync(b.subarray(0, n));`,
    "piped",
    true,
  );
  assert.equal(r.code, 0, r.err);
  assert.equal(String(r.out), "piped");
});

test("spawning a program that is not there throws, and nothing dies later", async () => {
  assert.throws(() => new D.Command("gots-no-such-program", { args: [] }).spawn(), D.errors.NotFound);
  await new Promise((done) => setTimeout(done, 100));
});

test("Unix datagram sockets are refused with why", () => {
  const r: any = listenUnixgram("/nonexistent/gots.sock");
  assert.equal(r.failed, true);
  assert.equal(r.name, "NotSupported");
  assert.match(r.message, /need Deno/);
});

test("a Unix socket that is not there is a NotFound", async () => {
  await assert.rejects(D.connect({ transport: "unix", path: "/nonexistent/gots.sock" }), D.errors.NotFound);
});

test("a write to a peer that reset fails without ending the program", async () => {
  const l = D.listen({ transport: "tcp", hostname: "127.0.0.1", port: 0 });
  const client = await D.connect({ transport: "tcp", hostname: "127.0.0.1", port: l.addr.port });
  const server = await l.accept();
  await client.write(new Uint8Array(8));
  await new Promise((done) => setTimeout(done, 30));
  server.close();
  await assert.rejects(async () => {
    for (let i = 0; i < 100; i++) {
      await client.write(new Uint8Array(1024));
      await new Promise((done) => setTimeout(done, 2));
    }
  });
  await new Promise((done) => setTimeout(done, 50));
  client.close();
  l.close();
});

test("a UDP address that cannot be bound says why", () => {
  assert.throws(() => D.listenDatagram({ transport: "udp", hostname: "192.0.2.1", port: 0 }), D.errors.AddrNotAvailable);
});

test("datagrams nobody receives are dropped, not kept without end", async () => {
  const to = D.listenDatagram({ transport: "udp", hostname: "127.0.0.1", port: 0 });
  const from = D.listenDatagram({ transport: "udp", hostname: "127.0.0.1", port: 0 });
  for (let i = 0; i < 3000; i++) {
    await from.send(new Uint8Array(1), to.addr);
    if (i % 50 === 0) await new Promise((done) => setTimeout(done, 1));
  }
  await new Promise((done) => setTimeout(done, 100));
  let kept = 0;
  const end = new Promise((done) => setTimeout(done, 200, null));
  while ((await Promise.race([to.receive(), end])) !== null) kept++;
  assert.ok(kept > 0 && kept <= 1024, `kept ${kept}`);
  to.close();
  from.close();
});
