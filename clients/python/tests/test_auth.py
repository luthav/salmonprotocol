import base64

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

from salmon.auth import KeyPair


def test_sign_verifies_with_pubkey():
    kp = KeyPair.generate()
    nonce = b"\x01\x02\x03\x04random-nonce"
    sig_b64 = kp.sign(base64.b64encode(nonce).decode())

    pub = Ed25519PublicKey.from_public_bytes(base64.b64decode(kp.pubkey_b64()))
    pub.verify(base64.b64decode(sig_b64), nonce)  # raises if bad


def test_pubkey_b64_is_32_bytes():
    kp = KeyPair.generate()
    assert len(base64.b64decode(kp.pubkey_b64())) == 32


def test_seed_round_trip():
    kp = KeyPair.generate()
    kp2 = KeyPair.from_seed_b64(kp.seed_b64())
    assert kp2.pubkey_b64() == kp.pubkey_b64()
