"""Single-file Python fixture exercising classes, inheritance, methods, calls, imports."""
import os
from collections import defaultdict


class Base:
    def greet(self):
        return "hello"


class Greeter(Base):
    def __init__(self, name: str):
        self.name = name
        self.counts = defaultdict(int)

    def greet(self):
        prefix = super().greet()
        self.counts[self.name] += 1
        return f"{prefix}, {self.name}!"


def main():
    g = Greeter(os.environ.get("USER", "world"))
    print(g.greet())
