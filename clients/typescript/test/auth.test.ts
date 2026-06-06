import crypto from "node:crypto";
import { describe, expect, it } from "vitest";
import { KeyPair, makeJwt } from "../src/auth.js";

describe("KeyPair", () => {
  it("signs a nonce verifiable by its public key", () => {
    const kp = KeyPair.generate();
    const nonce = Buffer.from("a-challenge-nonce-value");
    const sigB64 = kp.sign(nonce.toString("base64"));

    const pubRaw = Buffer.from(kp.pubkeyB64(), "base64");
    const pubKey = crypto.createPublicKey({
      key: { kty: "OKP", crv: "Ed25519", x: pubRaw.toString("base64url") },
      format: "jwk",
    });
    expect(crypto.verify(null, nonce, pubKey, Buffer.from(sigB64, "base64"))).toBe(true);
  });

  it("pubkey is 32 raw bytes", () => {
    expect(Buffer.from(KeyPair.generate().pubkeyB64(), "base64").length).toBe(32);
  });

  it("round-trips through a seed", () => {
    const kp = KeyPair.generate();
    const kp2 = KeyPair.fromSeedB64(kp.seedB64());
    expect(kp2.pubkeyB64()).toBe(kp.pubkeyB64());
  });
});

describe("makeJwt", () => {
  it("produces a nonce-bound HS256 token", () => {
    const secret = Buffer.from("shared-secret");
    const nonceB64 = Buffer.from("the-nonce").toString("base64");
    const token = makeJwt("wrk_1", nonceB64, secret);
    const [h, p, s] = token.split(".");
    const expSig = crypto.createHmac("sha256", secret).update(`${h}.${p}`).digest("base64url");
    expect(s).toBe(expSig);
    const claims = JSON.parse(Buffer.from(p, "base64url").toString());
    expect(claims.sub).toBe("wrk_1");
    expect(claims.nonce).toBe(nonceB64);
  });
});
