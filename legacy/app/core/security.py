import base64
import hashlib
import hmac
import secrets
import string


PBKDF2_ITERATIONS = 1_000_000
SALT_ALPHABET = string.ascii_letters + string.digits


def sha256_token(value: str) -> str:
    return hashlib.sha256(str(value).encode("utf-8")).hexdigest()


def hash_password(password: str, *, salt: str | None = None) -> str:
    actual_salt = salt or "".join(secrets.choice(SALT_ALPHABET) for _ in range(22))
    digest = hashlib.pbkdf2_hmac(
        "sha256",
        str(password).encode("utf-8"),
        actual_salt.encode("utf-8"),
        PBKDF2_ITERATIONS,
    )
    encoded = base64.b64encode(digest).decode("ascii").strip()
    return f"pbkdf2_sha256${PBKDF2_ITERATIONS}${actual_salt}${encoded}"


def verify_password(password: str, encoded: str) -> bool:
    try:
        algorithm, iterations, salt, expected = str(encoded).split("$", 3)
        if algorithm != "pbkdf2_sha256":
            return False
        digest = hashlib.pbkdf2_hmac(
            "sha256",
            str(password).encode("utf-8"),
            salt.encode("utf-8"),
            int(iterations),
        )
        actual = base64.b64encode(digest).decode("ascii").strip()
        return hmac.compare_digest(actual, expected)
    except (TypeError, ValueError):
        return False
