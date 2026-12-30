// host gives the runtime the part of Deno's API it uses when the program
// runs on Node.js instead: the synchronous file system, the process, and
// TCP, UDP and Unix sockets, over Node's own modules. It is copied from
// Deno as it is when Deno is there.
const g: any = globalThis;

function builtin(name: string): any {
  const p = g.process;
  try {
    return typeof p?.getBuiltinModule === "function" ? p.getBuiltinModule(name) ?? null : null;
  } catch {
    return null;
  }
}

if (g.Deno === undefined && builtin("node:fs") !== null) install();

function install(): void {
  const fs = builtin("node:fs");
  const os = builtin("node:os");
  const path = builtin("node:path");
  const cp = builtin("node:child_process");
  const net = builtin("node:net");
  const dgram = builtin("node:dgram");
  const crypto = builtin("node:crypto");
  const util = builtin("node:util");

  const proc = g.process;

  // The Deno error classes, each raised for the Node error codes that
  // mean it, so code checking instanceof, as Go's os and net do, works.
  const classes: any = {};
  const byCode: Record<string, string> = {
    ENOENT: "NotFound",
    EACCES: "PermissionDenied",
    EPERM: "PermissionDenied",
    EEXIST: "AlreadyExists",
    EISDIR: "IsADirectory",
    ERR_FS_EISDIR: "IsADirectory",
    ENOTDIR: "NotADirectory",
    EBADF: "BadResource",
    EAGAIN: "WouldBlock",
    EINTR: "Interrupted",
    ETIMEDOUT: "TimedOut",
    ECONNREFUSED: "ConnectionRefused",
    ECONNRESET: "ConnectionReset",
    ECONNABORTED: "ConnectionAborted",
    ENOTCONN: "NotConnected",
    EADDRINUSE: "AddrInUse",
    EADDRNOTAVAIL: "AddrNotAvailable",
    EPIPE: "BrokenPipe",
    ENETUNREACH: "NetworkUnreachable",
    EHOSTUNREACH: "HostUnreachable",
    ENOTSUP: "NotSupported",
    EOPNOTSUPP: "NotSupported",
  };
  for (const name of [
    "NotFound", "PermissionDenied", "AlreadyExists", "IsADirectory",
    "NotADirectory", "BadResource", "WouldBlock", "Interrupted", "TimedOut",
    "ConnectionRefused", "ConnectionReset", "ConnectionAborted",
    "NotConnected", "AddrInUse", "AddrNotAvailable", "BrokenPipe",
    "NetworkUnreachable", "HostUnreachable", "NotSupported", "InvalidData",
    "UnexpectedEof", "WriteZero",
  ]) {
    classes[name] = class extends Error {
      constructor(message = "") {
        super(message);
        this.name = name;
      }
    };
  }

  // denoError is e as the Deno error class that names its code.
  function denoError(e: any): any {
    const name = byCode[e?.code] ?? "InvalidData";
    const C = classes[name] ?? classes.InvalidData;
    const err = new C(e?.message ?? String(e));
    (err as any).code = e?.code;
    return err;
  }

  function raise(e: any): never {
    throw denoError(e);
  }

  // errnoError is the Deno error of a libuv error number, for what.
  function errnoError(errno: number, what: string): any {
    const code = util.getSystemErrorName(errno);
    return denoError(Object.assign(new Error(what + " " + code), { code }));
  }

  // blocking runs f again while its descriptor is not ready: Node makes
  // pipes and terminals non-blocking once process.stdin or stdout is
  // used, and Deno's calls wait.
  const pause = new Int32Array(new SharedArrayBuffer(4));
  function blocking(f: () => number): number {
    for (;;) {
      try {
        return f();
      } catch (e: any) {
        if (e?.code !== "EAGAIN") raise(e);
        Atomics.wait(pause, 0, 0, 1);
      }
    }
  }

  // The synchronous file system, as Deno's FsFile and stat expose it.
  class FsFile {
    private fd: number;
    private pos = 0;
    private append: boolean;
    private seekable: boolean;
    rid: number;

    constructor(fd: number, append: boolean) {
      this.fd = fd;
      this.rid = fd;
      this.append = append;
      // A pipe, a socket or a terminal is read and written where it is.
      const s = fs.fstatSync(fd);
      this.seekable = s.isFile() || s.isBlockDevice();
    }

    private at(): number | null {
      return this.seekable ? this.pos : null;
    }

    readSync(b: Uint8Array): number | null {
      const n = blocking(() => fs.readSync(this.fd, b, 0, b.length, this.at()));
      if (n === 0) return null;
      this.pos += n;
      return n;
    }

    writeSync(b: Uint8Array): number {
      const n = blocking(() => fs.writeSync(this.fd, b, 0, b.length, this.append ? null : this.at()));
      this.pos += n;
      return n;
    }

    seekSync(offset: number, whence: number): number {
      const base = whence === 0 ? 0 : whence === 1 ? this.pos : this.statSync().size;
      // Node reads position -1 as "where the file is".
      if (base + offset < 0) raise(Object.assign(new Error("negative position"), { code: "EINVAL" }));
      this.pos = base + offset;
      return this.pos;
    }

    statSync(): any {
      try {
        return denoStat(fs.fstatSync(this.fd));
      } catch (e) {
        raise(e);
      }
    }

    syncSync(): void {
      try {
        fs.fsyncSync(this.fd);
      } catch (e) {
        raise(e);
      }
    }

    truncateSync(size: number): void {
      try {
        fs.ftruncateSync(this.fd, size);
      } catch (e) {
        raise(e);
      }
      if (this.pos > size) this.pos = size;
    }

    close(): void {
      try {
        fs.closeSync(this.fd);
      } catch (e) {
        raise(e);
      }
    }
  }

  function denoStat(s: any): any {
    return {
      isFile: s.isFile(),
      isDirectory: s.isDirectory(),
      isSymlink: s.isSymbolicLink(),
      size: s.size,
      mode: s.mode,
      mtime: s.mtime,
      atime: s.atime,
      birthtime: s.birthtime,
      dev: s.dev,
      ino: s.ino,
      nlink: s.nlink,
      uid: s.uid,
      gid: s.gid,
    };
  }

  function wrap(f: () => any): any {
    try {
      return f();
    } catch (e) {
      raise(e);
    }
  }

  const stdout = {
    writeSync: (b: Uint8Array): number => blocking(() => fs.writeSync(1, b, 0, b.length)),
  };
  const stderr = {
    writeSync: (b: Uint8Array): number => blocking(() => fs.writeSync(2, b, 0, b.length)),
  };
  const stdin = {
    readSync: (b: Uint8Array): number | null => {
      const n = blocking(() => fs.readSync(0, b, 0, b.length, null));
      return n === 0 ? null : n;
    },
  };

  // makeTemp makes something with create under a new random name, trying
  // another when the name is taken; create refuses a taken name itself.
  function makeTemp(opts: any, create: (full: string) => void): string {
    const dir = opts?.dir ?? os.tmpdir();
    const prefix = opts?.prefix ?? "";
    const suffix = opts?.suffix ?? "";
    for (;;) {
      const full = path.join(dir, prefix + crypto.randomBytes(6).toString("hex") + suffix);
      try {
        create(full);
        return full;
      } catch (e: any) {
        if (e?.code !== "EEXIST") raise(e);
      }
    }
  }

  // Deno's listen binds synchronously, and Go reads the address right
  // after: Node's net.Server.listen would bind on the next tick, so the
  // handle is set up through the same private path listen uses.
  // shortcut: Node's private _listen2/_createServerHandle, revisit if they go.
  function listenNow(server: any, address: string, port: number, addressType: number): void {
    // A failure is reported synchronously below; the event Node raises for
    // it later must not end the program.
    server.on("error", () => {});
    if (typeof server._listen2 !== "function") {
      if (addressType === -1) server.listen(address);
      else server.listen(port, address);
      return;
    }
    if (addressType === -1) server._pipeName = address;
    server._listen2(address, port, addressType, 511);
    if (server._handle === null || server._handle === undefined) throw listenError(address, port, addressType);
  }

  // listenError is why listening failed, which Node only tells later: the
  // same steps are taken again for their error number.
  function listenError(address: string, port: number, addressType: number): any {
    const made = net._createServerHandle?.(address, port, addressType, undefined, 0);
    let errno = made;
    if (typeof made !== "number" && made) {
      errno = made.listen(511);
      made.close();
    }
    if (typeof errno === "number" && errno < 0) return errnoError(errno, "listen");
    return new classes.InvalidData("listen failed");
  }

  class Conn {
    private socket: any;
    private transport: string;
    private iter: AsyncIterator<Uint8Array>;
    private have: Uint8Array | null = null;
    private off = 0;

    constructor(socket: any, type: string) {
      this.socket = socket;
      this.transport = type;
      // Reads and writes report a socket's errors; one raised while neither
      // is under way must not end the program.
      socket.on("error", () => {});
      // The plain iterator destroys the socket at the end of the stream,
      // and with it the side still to be written.
      this.iter = socket.iterator({ destroyOnReturn: false });
    }

    get localAddr(): any {
      return this.addr(true);
    }

    get remoteAddr(): any {
      return this.addr(false);
    }

    private addr(local: boolean): any {
      const a = this.socket.address?.();
      if (this.transport === "unix" || this.transport === "unixpacket") {
        return { transport: "unix", path: typeof a === "string" ? a : "" };
      }
      return {
        transport: "tcp",
        hostname: local ? this.socket.localAddress : this.socket.remoteAddress,
        port: local ? this.socket.localPort : this.socket.remotePort,
      };
    }

    async read(b: Uint8Array): Promise<number | null> {
      for (;;) {
        if (this.have !== null) {
          const n = Math.min(b.length, this.have.length - this.off);
          b.set(this.have.subarray(this.off, this.off + n), 0);
          this.off += n;
          if (this.off === this.have.length) this.have = null;
          return n;
        }
        const r = await this.iter.next();
        if (r.done) return null;
        this.have = r.value;
        this.off = 0;
      }
    }

    write(b: Uint8Array): Promise<number> {
      return new Promise((resolve, reject) => {
        this.socket.write(b, (e: any) => (e ? reject(e) : resolve(b.length)));
      });
    }

    closeWrite(): void {
      this.socket.end();
    }

    close(): void {
      this.socket.destroy();
    }

    setNoDelay(v: boolean): void {
      this.socket.setNoDelay?.(v);
    }
  }

  class Listener {
    private server: any;
    private type: string;
    private waiting: { resolve: (c: any) => void; reject: (e: any) => void } | null = null;
    private queue: any[] = [];
    private error: any = null;

    constructor(server: any, type: string) {
      this.server = server;
      this.type = type;
      server.on("connection", (socket: any) => {
        socket.pause();
        socket.on("error", () => {});
        if (this.waiting !== null) {
          const w = this.waiting;
          this.waiting = null;
          w.resolve(new Conn(socket, this.type));
        } else if (this.queue.length < 511) {
          this.queue.push(socket);
        } else {
          socket.destroy();
        }
      });
      server.on("error", (e: any) => {
        this.error = e;
        if (this.waiting !== null) {
          const w = this.waiting;
          this.waiting = null;
          w.reject(e);
        }
      });
    }

    get addr(): any {
      const a = this.server.address?.();
      if (this.type === "unix") return { transport: "unix", path: typeof a === "string" ? a : this.server._pipeName ?? "" };
      if (a === null) return { transport: "tcp", hostname: "", port: 0 };
      return { transport: "tcp", hostname: a.address, port: a.port };
    }

    accept(): Promise<Conn> {
      if (this.queue.length > 0) return Promise.resolve(new Conn(this.queue.shift(), this.type));
      if (this.error !== null) return Promise.reject(this.error);
      return new Promise((resolve, reject) => {
        this.waiting = { resolve, reject };
      });
    }

    close(): void {
      for (const c of this.queue) c.destroy();
      this.queue = [];
      try {
        this.server.close();
      } catch {
        // Closed already.
      }
      if (this.waiting !== null) {
        const w = this.waiting;
        this.waiting = null;
        w.reject(Object.assign(new Error("listener closed"), { name: "BadResource" }));
      }
    }
  }

  class DatagramConn {
    private socket: any;
    private pending: { resolve: (r: [Uint8Array, any]) => void; reject: (e: any) => void } | null = null;
    private queue: [Uint8Array, any][] = [];
    private error: any = null;

    constructor(socket: any) {
      this.socket = socket;
      socket.on("message", (msg: Uint8Array, rinfo: any) => {
        const from = { transport: "udp", hostname: rinfo.address, port: rinfo.port };
        if (this.pending !== null) {
          const p = this.pending;
          this.pending = null;
          p.resolve([msg, from]);
        } else if (this.queue.length < 1024) {
          // As a full socket buffer does, drop what nobody is reading.
          this.queue.push([msg, from]);
        }
      });
      socket.on("error", (e: any) => {
        this.error = e;
        if (this.pending !== null) {
          const p = this.pending;
          this.pending = null;
          p.reject(e);
        }
      });
    }

    get addr(): any {
      const a = this.socket.address();
      return { transport: "udp", hostname: a.address, port: a.port };
    }

    receive(): Promise<[Uint8Array, any]> {
      if (this.queue.length > 0) return Promise.resolve(this.queue.shift()!);
      if (this.error !== null) return Promise.reject(this.error);
      return new Promise((resolve, reject) => {
        this.pending = { resolve, reject };
      });
    }

    send(b: Uint8Array, to: any): Promise<number> {
      if (to.transport !== "udp") {
        return Promise.reject(Object.assign(new Error("Unix datagrams need Deno"), { name: "NotSupported" }));
      }
      return new Promise((resolve, reject) => {
        this.socket.send(b, to.port, to.hostname, (e: any) => (e ? reject(e) : resolve(b.length)));
      });
    }

    close(): void {
      if (this.pending !== null) {
        const p = this.pending;
        this.pending = null;
        p.reject(Object.assign(new Error("socket closed"), { name: "BadResource" }));
      }
      try {
        this.socket.close();
      } catch {
        // Closed already.
      }
    }
  }

  function connect(opts: any): Promise<Conn> {
    return new Promise((resolve, reject) => {
      // allowHalfOpen: the peer closing its side leaves ours to write, as
      // in Go; Node would close it too.
      const socket = opts.transport === "unix"
        ? net.createConnection({ path: opts.path, allowHalfOpen: true })
        : net.createConnection({ host: opts.hostname, port: opts.port, allowHalfOpen: true });
      const failed = (e: any) => reject(denoError(e));
      socket.once("error", failed);
      socket.once("connect", () => {
        socket.off("error", failed);
        resolve(new Conn(socket, opts.transport));
      });
    });
  }

  function listen(opts: any): Listener {
    const server = net.createServer({ allowHalfOpen: true });
    if (opts.transport === "unix") {
      listenNow(server, opts.path, -1, -1);
    } else {
      const hostname = opts.hostname === "" ? "0.0.0.0" : opts.hostname;
      listenNow(server, hostname, opts.port, hostname.includes(":") ? 6 : 4);
    }
    return new Listener(server, opts.transport);
  }

  // listenDatagram binds synchronously, as Deno does: Node's dgram.bind
  // defers to the next tick, so the UDP handle is bound first and handed
  // to the socket.
  // shortcut: Node's private udp_wrap handle, revisit if it goes.
  function listenDatagram(opts: any): DatagramConn {
    if (opts.transport !== "udp") {
      throw Object.assign(new Error("Unix datagrams need Deno"), { name: "NotSupported" });
    }
    const hostname = opts.hostname === "" ? "0.0.0.0" : opts.hostname;
    const family = hostname.includes(":") ? 6 : 4;
    const type = family === 6 ? "udp6" : "udp4";
    const socket = dgram.createSocket(type);
    let failure: any = null;
    socket.on("error", (e: any) => {
      if (failure === null) failure = e;
    });
    const UDP = proc.binding?.("udp_wrap")?.UDP;
    if (typeof UDP === "function") {
      const handle = new UDP(family);
      const errno = handle[family === 6 ? "bind6" : "bind"](hostname, opts.port, 0);
      if (errno !== 0) {
        handle.close();
        throw errnoError(errno, "bind");
      }
      socket.bind(handle);
    } else {
      socket.bind(opts.port, hostname);
    }
    if (failure !== null) throw failure;
    return new DatagramConn(socket);
  }

  class Command {
    private cmd: string;
    private opts: any;

    constructor(cmd: string, opts: any = {}) {
      this.cmd = cmd;
      this.opts = opts;
    }

    private env(): any {
      if (this.opts.clearEnv) return this.opts.env ?? {};
      return { ...proc.env, ...(this.opts.env ?? {}) };
    }

    outputSync(): any {
      const r = cp.spawnSync(this.cmd, this.opts.args ?? [], {
        cwd: this.opts.cwd ?? undefined,
        env: this.env(),
        stdio: ["ignore", "pipe", "pipe"],
        // Node kills a program past 1 MiB of output; Deno has no limit.
        maxBuffer: Infinity,
        windowsHide: true,
      });
      if (r.error !== undefined) raise(r.error);
      return {
        success: r.status === 0,
        code: r.status ?? 128 + (os.constants.signals[r.signal] ?? 0),
        signal: r.signal,
        stdout: r.stdout ?? new Uint8Array(0),
        stderr: r.stderr ?? new Uint8Array(0),
      };
    }

    spawn(): any {
      const child = cp.spawn(this.cmd, this.opts.args ?? [], {
        cwd: this.opts.cwd ?? undefined,
        env: this.env(),
        stdio: "ignore",
        detached: true,
        windowsHide: true,
      });
      // Node tells of a program that cannot start by an event, later, which
      // ends the process if unheard; Deno throws here.
      child.on("error", () => {});
      if (child.pid === undefined) {
        raise(Object.assign(new Error("cannot start " + this.cmd), { code: "ENOENT" }));
      }
      child.unref();
      return child;
    }
  }

  const env = {
    get: (k: string): string | undefined => proc.env[k],
    set: (k: string, v: string): void => {
      proc.env[k] = v;
    },
    delete: (k: string): void => {
      delete proc.env[k];
    },
    toObject: (): Record<string, string> => ({ ...proc.env }),
  };

  const platform: string = proc.platform === "win32" ? "windows" : proc.platform;

  g.Deno = {
    build: { os: platform, arch: proc.arch, vendor: "node", env: {} },
    args: proc.argv.slice(2),
    mainModule: proc.argv[1] ?? "main",
    pid: proc.pid,
    ppid: proc.ppid,
    exit: (code = 0): never => {
      proc.exit(code);
      throw new Error("exit " + code);
    },
    env,
    permissions: { querySync: () => ({ state: "granted" }) },
    uid: () => (typeof proc.getuid === "function" ? proc.getuid() : -1),
    gid: () => (typeof proc.getgid === "function" ? proc.getgid() : -1),
    cwd: () => proc.cwd(),
    chdir: (dir: string) => proc.chdir(dir),
    hostname: () => os.hostname(),
    execPath: () => proc.execPath,
    stdin,
    stdout,
    stderr,
    errors: classes,
    statSync: (p: string) => wrap(() => denoStat(fs.statSync(p))),
    lstatSync: (p: string) => wrap(() => denoStat(fs.lstatSync(p))),
    readFileSync: (p: string) => wrap(() => fs.readFileSync(p)),
    writeFileSync: (p: string, data: Uint8Array, opts?: any) =>
      wrap(() => fs.writeFileSync(p, data, opts?.mode === undefined ? undefined : { mode: opts.mode })),
    readDirSync: (p: string) =>
      wrap(() => fs.readdirSync(p, { withFileTypes: true }).map((d: any) => ({
        name: d.name,
        isFile: d.isFile(),
        isDirectory: d.isDirectory(),
        isSymlink: d.isSymbolicLink(),
      }))),
    mkdirSync: (p: string, opts?: any) => wrap(() => fs.mkdirSync(p, { mode: opts?.mode, recursive: opts?.recursive === true })),
    // Node's rmSync refuses a directory, even an empty one, without
    // recursive; Deno removes it.
    removeSync: (p: string, opts?: any) => wrap(() => {
      if (opts?.recursive === true) fs.rmSync(p, { recursive: true, force: false });
      else if (fs.lstatSync(p).isDirectory()) fs.rmdirSync(p);
      else fs.unlinkSync(p);
    }),
    renameSync: (a: string, b: string) => wrap(() => fs.renameSync(a, b)),
    chmodSync: (p: string, mode: number) => wrap(() => fs.chmodSync(p, mode)),
    truncateSync: (p: string, size: number) => wrap(() => fs.truncateSync(p, size)),
    symlinkSync: (target: string, p: string) => wrap(() => fs.symlinkSync(target, p)),
    readLinkSync: (p: string) => wrap(() => fs.readlinkSync(p)),
    realPathSync: (p: string) => wrap(() => fs.realpathSync(p)),
    // Only the owner may enter a temporary directory, as Deno and Go make it.
    makeTempDirSync: (opts: any) => makeTemp(opts, (full) => fs.mkdirSync(full, { mode: 0o700 })),
    makeTempFileSync: (opts: any) => makeTemp(opts, (full) => fs.closeSync(fs.openSync(full, "wx", 0o600))),
    openSync: (p: string, opts: any = {}) => wrap(() => {
      let flags = 0;
      if (opts.read && opts.write) flags |= fs.constants.O_RDWR;
      else if (opts.write) flags |= fs.constants.O_WRONLY;
      else flags |= fs.constants.O_RDONLY;
      if (opts.append) flags |= fs.constants.O_APPEND;
      if (opts.create) flags |= fs.constants.O_CREAT;
      if (opts.createNew) flags |= fs.constants.O_CREAT | fs.constants.O_EXCL;
      if (opts.truncate) flags |= fs.constants.O_TRUNC;
      return new FsFile(fs.openSync(p, flags, opts.mode ?? 0o666), opts.append === true);
    }),
    connect,
    listen,
    listenDatagram,
    Command,
  };
}
