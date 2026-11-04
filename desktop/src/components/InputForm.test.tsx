import { describe, test, expect, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { InputForm } from "./InputForm";
import type { InputView } from "../mygo";

afterEach(cleanup);

function makeInput(overrides: Partial<InputView> = {}): InputView {
  return {
    name: "field_key",
    label: "Field Label",
    description: "A hint",
    default: "",
    required: false,
    ...overrides,
  };
}

describe("InputForm", () => {
  test("必填项为空时运行按钮禁用", () => {
    const inputs: InputView[] = [
      makeInput({ name: "req1", label: "Required Field", required: true, default: "" }),
    ];

    render(
      <InputForm inputs={inputs} values={{}} onChange={() => {}} canRun={true} onRun={() => {}} />
    );

    const runButton = screen.getByRole("button", { name: /运行/ });
    expect(runButton).toBeDisabled();
  });

  test("Default 值预填到输入框", () => {
    const inputs: InputView[] = [
      makeInput({ name: "f1", label: "With Default", default: "prefilled-value" }),
    ];

    render(
      <InputForm
        inputs={inputs}
        values={{ f1: "prefilled-value" }}
        onChange={() => {}}
        canRun={true}
        onRun={() => {}}
      />
    );

    const input = screen.getByDisplayValue("prefilled-value");
    expect(input).toBeInTheDocument();
  });

  test("Label 作为可见标题渲染，name 不出现在界面上", () => {
    const inputs: InputView[] = [
      makeInput({ name: "internal_key_xyz", label: "Visible Title" }),
    ];

    render(
      <InputForm inputs={inputs} values={{}} onChange={() => {}} canRun={true} onRun={() => {}} />
    );

    expect(screen.getByText("Visible Title")).toBeInTheDocument();
    expect(screen.queryByText("internal_key_xyz")).toBeNull();
  });

  test("非必填项为空不阻止运行", () => {
    const inputs: InputView[] = [
      makeInput({ name: "opt1", label: "Optional", required: false, default: "" }),
    ];

    render(
      <InputForm inputs={inputs} values={{}} onChange={() => {}} canRun={true} onRun={() => {}} />
    );

    const runButton = screen.getByRole("button", { name: /运行/ });
    expect(runButton).not.toBeDisabled();
  });
});
