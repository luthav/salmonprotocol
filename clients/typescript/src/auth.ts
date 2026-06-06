// ed25519 identity + nonce-bound HS256 JWT for Salmon workers (mirrors salmon.auth).
import crypto, { type KeyObject } from "node:crypto";

// PKCS#8 DER prefix for an Ed25519 private key, followed by the 32-byte seed.
const ED25519_PKCS8_PREFIX = Buffer.from("302e020100300506032b657004220420", "hex");

export class KeyPair {
  private constructor(private readonly priv: KeyObject) {}

  static generate(): KeyPair {
    const { privateKey } = crypto.generateKeyPairSync("ed25519");
    return new KeyPair(privateKey);
  }

  static fromSeedB64(seedB64: string): KeyPair {
    const seed = Buffer.from(seedB64, "base64");
    const der = Buffer.concat([ED25519_PKCS8_PREFIX, seed]);
    return new KeyPair(crypto.createPrivateKey({ key: der, format: "der", type: "pkcs8" }));
  }

  pubkeyB64(): string {
    const jwk = crypto.createPublicKey(this.priv).export({ format: "jwk" }) as { x: string };
    return Buffer.from(jwk.x, "base64url").toString("base64");
  }

  seedB64(): string {
    const jwk = this.priv.export({ format: "jwk" }) as { d: string };
    return Buffer.from(jwk.d, "base64url").toString("base64");
  }

  /** Sign the raw bytes obtained by base64-decoding nonceB64. */
  sign(nonceB64: string): string {
    const nonce = Buffer.from(nonceB64, "base64");
    return crypto.sign(null, nonce, this.priv).toString("base64");
  }
}

/** Mint a nonce-bound HS256 JWT credential (matches the Go JWTAuthenticator). */
export function makeJwt(sub: string, nonceB64: string, secret: Buffer): string {
  const b64url = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url");
  const header = b64url({ alg: "HS256", typ: "JWT" });
  const payload = b64url({ sub, nonce: nonceB64, exp: Math.floor(Date.now() / 1000) + 60 });
  const data = `${header}.${payload}`;
  const sig = crypto.createHmac("sha256", secret).update(data).digest("base64url");
  return `${data}.${sig}`;
}
