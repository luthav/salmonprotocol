// Prints "<seedB64> <pubkeyB64>" for a fresh ed25519 keypair (used by demos/tests).
import { KeyPair } from "../src/index.js";

const k = KeyPair.generate();
process.stdout.write(`${k.seedB64()} ${k.pubkeyB64()}`);
