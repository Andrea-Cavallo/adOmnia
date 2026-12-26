"""Fixture project for the Remote SSH language tests (P6)."""


def greet(who: str) -> str:
    return f"hello {who}"


if __name__ == "__main__":
    print(greet("remote"))
