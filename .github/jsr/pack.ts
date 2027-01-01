// pack writes the package as it goes to JSR: every module of deno/ as
// JavaScript with its declarations beside it, and a deno.json that exports
// those. What is published does the same as deno/; but JSR keeps in memory
// the whole syntax tree of every TypeScript module of a package, more of it
// than it has for one this size, and of JavaScript only the declarations'.
//
//   deno run --allow-read --allow-write --allow-env .github/jsr/pack.ts <out>
import ts from "typescript";

const out = Deno.args[0];
if (!out) throw new Error("usage: pack.ts <directory to write to>");

const options: ts.CompilerOptions = {
  target: ts.ScriptTarget.ESNext,
  module: ts.ModuleKind.ESNext,
  verbatimModuleSyntax: true,
  useDefineForClassFields: true,
  newLine: ts.NewLineKind.LineFeed,
};

// The Go type checker has checked what gots writes.
const nocheck = "// @ts-nocheck\n";

/** once is declarations without the property TypeScript also declares a
 * generator method named by a symbol as. */
const once = (code: string) => code.replace(/^\s*\[Symbol\.\w+\]: \(\) => .*;\n/gm, "");

/** modules are the TypeScript modules under dir, without the tests. */
function* modules(dir: string): Generator<string> {
  for (const e of Deno.readDirSync(dir)) {
    const p = `${dir}/${e.name}`;
    if (e.isDirectory) yield* modules(p);
    else if (e.name.endsWith(".ts") && !e.name.endsWith("_test.ts")) yield p;
  }
}

/** toJS has the modules that code imports be the JavaScript ones. */
const toJS = (code: string) =>
  code.replace(/^((?:import|export)\b[^"\n]*from |import |\} from |.*\bimport\()"(\.[^"\n]+)\.ts"/gm, '$1"$2.js"');

const text = (p: string) => Deno.readTextFileSync(p);
function write(path: string, code: string) {
  Deno.mkdirSync(path.slice(0, path.lastIndexOf("/")), { recursive: true });
  Deno.writeTextFileSync(path, code);
}

/** tight is code with tabs for its indents, unless a string runs over lines. */
const tight = (code: string) =>
  code.includes("`") ? code : code.replace(/^(?: {4})+/gm, (m) => "\t".repeat(m.length / 4));

/** imported are the modules that the code at path imports. */
function imported(path: string, code: string): string[] {
  return [...code.matchAll(/(?:from|import) ?\(?"(\.[^"\n]+)\.js"/g)]
    .map((m) => new URL(m[1], `file:///${path}`).pathname.slice(1));
}

const config = JSON.parse(text("deno.json"));
const types = new Map<string, string>(); // of each module, by its path without .ts
let size = 0;
for (const path of modules("deno")) {
  const src = text(path), fileName = path.slice(path.lastIndexOf("/") + 1), name = path.slice(0, -3);
  const internal = path.startsWith("deno/_gots/");
  const js = ts.transpileModule(src, { compilerOptions: { ...options, removeComments: true }, fileName, reportDiagnostics: true });
  const [wrong] = js.diagnostics ?? [];
  if (wrong) throw new Error(`${path}: ${ts.flattenDiagnosticMessageText(wrong.messageText, "\n")}`);
  const code = `/* @ts-self-types="./${fileName.slice(0, -3)}.d.ts" */\n${tight(toJS(js.outputText))}`;
  write(`${out}/${name}.js`, code);
  size += code.length;
  const declared = { ...options, declaration: true, isolatedDeclarations: true, removeComments: internal };
  types.set(name, nocheck + tight(once(toJS(ts.transpileDeclaration(src, { compilerOptions: declared, fileName }).outputText))));
}

// What the exported modules' declarations never lead to needs none.
const seen = new Set<string>();
const next = Object.values<string>(config.exports).map((v) => v.replace(/^\.\/|\.ts$/g, ""));
for (let name = next.pop(); name !== undefined; name = next.pop()) {
  const code = types.get(name);
  if (code === undefined) throw new Error(`${name}.ts is imported, and is not there`);
  if (seen.has(name)) continue;
  seen.add(name);
  next.push(...imported(name, code));
}
for (const [name, code] of types) {
  const kept = seen.has(name) ? code : "export {};\n";
  write(`${out}/${name}.d.ts`, kept);
  size += kept.length;
}

for (const [k, v] of Object.entries<string>(config.exports)) config.exports[k] = v.replace(/\.ts$/, ".js");
config.publish = { include: ["deno/**/*.js", "deno/**/*.d.ts", "README.md", "LICENSE"] };
write(`${out}/deno.json`, JSON.stringify(config, null, 2) + "\n");
for (const f of ["README.md", "LICENSE"]) Deno.copyFileSync(f, `${out}/${f}`);
console.log(`${types.size} modules, ${seen.size} with declarations, ${(size / 1e6).toFixed(1)} MB`);
