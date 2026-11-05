import type { InputView } from "../mygo";

interface InputFormProps {
  inputs: InputView[];
  values: Record<string, string>;
  onChange: (name: string, value: string) => void;
  canRun: boolean;
  onRun: () => void;
}

/**
 * A form generated from case inputs. Label is the visible title, Description
 * is the hint, Default prefills. Name is an internal key and never appears
 * on screen.
 */
/**
 * 有效值：给了这个键就用给的值（包括用户清空后的空串），没给才落到默认值。
 * 和 suite.ResolveInputs / API.Run 同一条规则，也和下面输入框里显示的值
 * 逐字相同——界面显示的和实际跑的必须是同一个值。
 */
function effectiveValue(inp: InputView, values: Record<string, string>): string {
  return values[inp.name] ?? inp.default ?? "";
}

export function InputForm({ inputs, values, onChange, canRun, onRun }: InputFormProps) {
  // 必填指的是有效值非空。此前判的是「没有用户值且没有默认值」，于是一个
  // 被清空的预填必填框永远不算缺失，运行照常发起，空值一路到达引擎。
  const missingRequired = inputs.filter(
    (inp) => inp.required && effectiveValue(inp, values) === ""
  );
  const runDisabled = !canRun || missingRequired.length > 0;

  return (
    <div className="input-form">
      {inputs.map((inp) => (
        <div key={inp.name} className="input-field">
          <label>
            <span className="input-label">{inp.label}</span>
            {inp.description && (
              <span className="input-hint">{inp.description}</span>
            )}
            <input
              type="text"
              value={effectiveValue(inp, values)}
              onChange={(e) => onChange(inp.name, e.target.value)}
              placeholder={inp.description || undefined}
            />
          </label>
        </div>
      ))}

      {missingRequired.length > 0 && (
        <p className="input-warning">
          {missingRequired.map((inp) => inp.label).join("、")} 未填写
        </p>
      )}

      <button
        className="run-button"
        disabled={runDisabled}
        onClick={onRun}
      >
        运行
      </button>
    </div>
  );
}
