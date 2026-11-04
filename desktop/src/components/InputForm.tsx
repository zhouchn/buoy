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
export function InputForm({ inputs, values, onChange, canRun, onRun }: InputFormProps) {
  // A required input blocks the run button when its effective value is empty
  // (no user value and no default).
  const missingRequired = inputs.filter(
    (inp) => inp.required && !values[inp.name] && !inp.default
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
              value={values[inp.name] ?? inp.default ?? ""}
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
