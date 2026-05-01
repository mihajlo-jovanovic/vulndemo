import { helper } from "./utils";
import React from "react";

class Greeter {
  constructor(name) {
    this.name = name;
  }
  greet() {
    return helper(this.name);
  }
}

function makeGreeter(name) {
  return new Greeter(name);
}
