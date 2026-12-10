// Build both module formats and mark each output directory with the right module type.
// No bundler: two tsc passes plus two package.json markers keep the package dependency-free.
import { execFileSync } from "node:child_process";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const tsc = join(root, "node_modules", "typescript", "bin", "tsc");

rmSync(join(root, "dist"), { recursive: true, force: true });

run("tsconfig.json");
run("tsconfig.cjs.json");

// Node decides how to interpret .js by the nearest package.json "type".
mkdirSync(join(root, "dist", "esm"), { recursive: true });
mkdirSync(join(root, "dist", "cjs"), { recursive: true });
writeFileSync(join(root, "dist", "esm", "package.json"), JSON.stringify({ type: "module" }, null, 2) + "\n");
writeFileSync(join(root, "dist", "cjs", "package.json"), JSON.stringify({ type: "commonjs" }, null, 2) + "\n");

console.log("built dist/esm, dist/cjs and dist/types");

function run(config) {
	execFileSync(process.execPath, [tsc, "-p", join(root, config)], { stdio: "inherit" });
}

