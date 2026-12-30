import { execFileSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

const dir = join(homedir(), ".wumode", "hub-builds");
const docker = (...args) =>
  execFileSync("docker", args, { encoding: "utf8" }).trim();
const { IMAGE, REVISION, RUN_ID } = process.env;
const pid = Number(process.env.BUILD_PID);
if (!Number.isSafeInteger(pid) || pid <= 0) throw Error("Invalid build PID");
process.kill(pid, 0);
const tagName = (image) => {
  if (image.startsWith("wumode:")) return image.slice("wumode:".length);
  throw Error("Invalid build identity");
};
const validImage = (image) => /^wumode:[\w.-]+$/.test(image);
const fileIn = (root, image) => join(root, "tag-" + tagName(image) + ".json");
const file = (image) => fileIn(dir, image);
const valid = (run) => /^tmp\.[a-zA-Z0-9]+$/.test(run);
if (!valid(RUN_ID) || !validImage(IMAGE) || !/^[a-f0-9]{40}$/.test(REVISION))
  throw Error("Invalid build identity");
if (
  process.env.DOCKER_HOST ||
  !/^(npipe|unix):/.test(
    docker("context", "inspect", "--format", "{{.Endpoints.docker.Host}}"),
  )
)
  throw Error("Local Docker only");
mkdirSync(dir, { recursive: true, mode: 0o700 });

function labeled(run, purpose, prefix) {
  return docker(
    purpose === "smoke" ? "ps" : "image",
    purpose === "smoke" ? "-aq" : "ls",
    ...(purpose === "smoke" ? ["--no-trunc"] : []),
    "--filter",
    `label=${prefix}.product=hub`,
    "--filter",
    `label=${prefix}.temporary=true`,
    "--filter",
    `label=${prefix}.run=` + run,
    "--filter",
    `label=${prefix}.purpose=` + purpose,
    ...(purpose === "release"
      ? ["--format", "{{.Repository}}:{{.Tag}}"]
      : []),
  );
}

function finish(run, record, recordDir) {
  const { image, revision } = record;
  if (!validImage(image) || !/^[a-f0-9]{40}$/.test(revision))
    throw Error("Invalid build record");
  {
    const probes = labeled(run, "smoke", "wumode");
    for (const id of probes.split("\n").filter(Boolean)) docker("rm", "-fv", id);
    const tags = labeled(run, "release", "wumode");
    if (tags.split("\n").includes(image)) {
      const id = docker("image", "inspect", "--format", "{{.Id}}", image);
      execFileSync("sh", ["deploy/pi/finish-image.sh"], {
        stdio: "inherit",
        env: {
          ...process.env,
          IMAGE: image,
          EXPECTED_ID: id,
          REVISION: revision,
          RUN_ID: run,
        },
      });
    }
  }
  const recordFile = fileIn(recordDir, image);
  if (existsSync(recordFile) && JSON.parse(readFileSync(recordFile, "utf8")).run === run)
    unlinkSync(recordFile);
}

function sweep(recordDir) {
  if (!existsSync(recordDir)) return;
  for (const name of readdirSync(recordDir)) {
    if (!/^tag-[\w.-]+\.json$/.test(name)) continue;
    try {
      const record = JSON.parse(readFileSync(join(recordDir, name), "utf8"));
      const run = record.run;
      if (!valid(run) || fileIn(recordDir, record.image) !== join(recordDir, name))
        continue;
      if (!Number.isSafeInteger(record.pid) || record.pid <= 0) continue;
      try {
        process.kill(record.pid, 0);
        continue;
      } catch (err) {
        if (err.code !== "ESRCH") continue;
      }
      finish(run, record, recordDir);
    } catch (e) {
      if (e.code !== "ENOENT")
        console.warn("Deferred cleanup for", run, e.message);
    }
  }
}

if (process.argv[2] === "begin") {
  sweep(dir);
  if (docker("image", "ls", "--format", "{{.Repository}}:{{.Tag}}", IMAGE))
    throw Error("Tag in use");
  writeFileSync(
    file(IMAGE),
    JSON.stringify({ pid, run: RUN_ID, image: IMAGE, revision: REVISION }),
    { flag: "wx", mode: 0o600 },
  );
} else if (process.argv[2] === "finish") {
  const record = JSON.parse(readFileSync(file(IMAGE), "utf8"));
  if (
    record.run !== RUN_ID ||
    record.pid !== pid ||
    record.image !== IMAGE ||
    record.revision !== REVISION
  )
    throw Error("Another build owns this run");
  finish(RUN_ID, record, dir);
} else throw Error("Expected begin or finish");
