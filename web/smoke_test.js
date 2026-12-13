// Smoke test for the WebAssembly playground compiler. Run after
// `go run ./cmd/qbe-dev playground -out web`:
//
//   node web/smoke_test.js
"use strict";

const fs = require("fs");
const path = require("path");
const vm = require("vm");

globalThis.require = require;
globalThis.fs = fs;
globalThis.path = path;
globalThis.TextEncoder = require("util").TextEncoder;
globalThis.TextDecoder = require("util").TextDecoder;
globalThis.performance ??= require("performance");
globalThis.crypto ??= require("crypto");

require("./wasm_exec.js");

const wasmPath = path.join(__dirname, "qbe-playground.wasm");
const examplesPath = path.join(__dirname, "examples.js");

async function main() {
  const sandbox = { window: {} };
  vm.runInNewContext(fs.readFileSync(examplesPath, "utf8"), sandbox);
  const examples = sandbox.window.QBE_EXAMPLES;
  if (!Array.isArray(examples) || !examples.some((example) => example.name === "hello")) {
    throw new Error("examples.js does not contain the generated examples");
  }

  const go = new Go();
  const result = await WebAssembly.instantiate(fs.readFileSync(wasmPath), go.importObject);
  go.run(result.instance);

  const deadline = Date.now() + 15000;
  while (typeof globalThis.qbeCompile !== "function" && Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
  if (typeof globalThis.qbeCompile !== "function") {
    throw new Error("qbeCompile was not registered");
  }

  const hello = examples.find((example) => example.name === "hello");
  const helloOut = globalThis.qbeCompile(hello.source, "arm64_apple", true, false);
  if (!helloOut.ok || !helloOut.output.includes(".text")) {
    throw new Error(`hello example did not compile: ${helloOut.error || "empty output"}`);
  }

  const source = `export function w $add(w %a, w %b) {
@start
	%sum =w add %a, %b
	ret %sum
}
`;
  for (const target of ["arm64_apple", "arm64", "amd64"]) {
    const out = globalThis.qbeCompile(source, target, true, false);
    if (!out.ok || !out.output.includes(".text") || out.bytes <= 0) {
      throw new Error(`${target}: expected assembly, got ${out.error || "empty output"}`);
    }
  }

  const bad = globalThis.qbeCompile("not valid qbe", "arm64_apple", true, false);
  if (bad.ok || !bad.error) {
    throw new Error("invalid input did not produce an error");
  }

  console.log("playground smoke test: ok");
}

main().then(
  () => process.exit(0),
  (error) => {
    console.error(error);
    process.exit(1);
  },
);
