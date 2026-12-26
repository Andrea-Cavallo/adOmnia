"""Fixture API for the Remote SSH project context test (P6.7)."""

from fastapi import FastAPI

app = FastAPI()


@app.get("/hello/{name}")
def hello(name: str) -> dict[str, str]:
    return {"message": f"fastapi says hello {name}"}
