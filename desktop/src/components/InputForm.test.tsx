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

  // I1：有默认值的必填项被清空之后，运行按钮此前照常可用——判的是
  // 「没有用户值且没有默认值」，于是有默认值就永远不算缺失，而送出去的
  // 却是用户的空值。
  test("有默认值的必填项被清空时运行按钮禁用", () => {
    const inputs: InputView[] = [
      makeInput({ name: "sn", label: "设备编号", required: true, default: "SN-DEFAULT" }),
    ];

    render(
      <InputForm
        inputs={inputs}
        values={{ sn: "" }}
        onChange={() => {}}
        canRun={true}
        onRun={() => {}}
      />
    );

    expect(screen.getByRole("button", { name: /运行/ })).toBeDisabled();
    expect(screen.getByText(/设备编号.*未填写/)).toBeInTheDocument();
  });

  test("有默认值的必填项在用户没碰过时不阻止运行", () => {
    const inputs: InputView[] = [
      makeInput({ name: "sn", label: "设备编号", required: true, default: "SN-DEFAULT" }),
    ];

    render(
      <InputForm inputs={inputs} values={{}} onChange={() => {}} canRun={true} onRun={() => {}} />
    );

    expect(screen.getByRole("button", { name: /运行/ })).not.toBeDisabled();
    // 界面上显示的值和实际会跑的值必须是同一个。
    expect(screen.getByDisplayValue("SN-DEFAULT")).toBeInTheDocument();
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
