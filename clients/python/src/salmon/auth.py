"""ed25519 identity for Salmon workers."""
from __future__ import annotations

import base64

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import (
    Ed25519PrivateKey,
    Ed25519PublicKey,
)

__all__ = ["KeyPair", "Ed25519PublicKey"]


class KeyPair:
    """An ed25519 keypair used as a worker's identity."""

    def __init__(self, private_key: Ed25519PrivateKey):
        self._priv = private_key

    @classmethod
    def generate(cls) -> "KeyPair":
        return cls(Ed25519PrivateKey.generate())

    @classmethod
    def from_seed_b64(cls, seed_b64: str) -> "KeyPair":
        seed = base64.b64decode(seed_b64)
        return cls(Ed25519PrivateKey.from_private_bytes(seed))

    def seed_b64(self) -> str:
        raw = self._priv.private_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PrivateFormat.Raw,
            encryption_algorithm=serialization.NoEncryption(),
        )
        return base64.b64encode(raw).decode()

    def pubkey_b64(self) -> str:
        raw = self._priv.public_key().public_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PublicFormat.Raw,
        )
        return base64.b64encode(raw).decode()

    def sign(self, nonce_b64: str) -> str:
        """Sign the raw bytes obtained by base64-decoding ``nonce_b64``."""
        nonce = base64.b64decode(nonce_b64)
        sig = self._priv.sign(nonce)
        return base64.b64encode(sig).decode()
