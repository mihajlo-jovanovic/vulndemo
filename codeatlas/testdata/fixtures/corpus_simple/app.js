import { helper } from "./utils";

class App {
  constructor(name) {
    this.name = name;
  }
  run() {
    return helper(this.name);
  }
}

function start(name) {
  const app = new App(name);
  return app.run();
}
