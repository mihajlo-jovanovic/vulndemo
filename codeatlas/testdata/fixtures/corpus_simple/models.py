class User:
    def __init__(self, name: str):
        self.name = name


class Session:
    def __init__(self, user: User):
        self.user = user

    def describe(self) -> str:
        return f"session for {self.user.name}"
