from .models import User, Session


class Authenticator:
    def __init__(self):
        self.sessions = []

    def login(self, name: str) -> Session:
        user = User(name)
        session = Session(user)
        self.sessions.append(session)
        return session
