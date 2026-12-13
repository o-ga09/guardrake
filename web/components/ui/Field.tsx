import { useId, type InputHTMLAttributes, type ReactNode, type Ref, type SelectHTMLAttributes, type TextareaHTMLAttributes } from "react";

const control =
  "w-full rounded-md border border-border-control bg-surface px-3 text-body placeholder:text-text-muted disabled:opacity-45 aria-invalid:border-danger-text";

type ControlProps = { id: string; "aria-describedby"?: string; "aria-invalid"?: true };

function Field({
  label,
  hint,
  error,
  children,
}: {
  label: string;
  hint?: string;
  error?: string;
  children: (props: ControlProps) => ReactNode;
}) {
  const id = useId();
  const described = error ? `${id}-error` : hint ? `${id}-hint` : undefined;
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <label htmlFor={id} className="text-body-strong">
        {label}
      </label>
      {children({ id, "aria-describedby": described, "aria-invalid": error ? true : undefined })}
      {error ? (
        <p id={`${id}-error`} className="text-body-sm text-danger-text">
          {error}
        </p>
      ) : (
        hint && (
          <p id={`${id}-hint`} className="text-body-sm text-text-muted">
            {hint}
          </p>
        )
      )}
    </div>
  );
}

type Common = { label: string; hint?: string; error?: string };
type Bare<T> = Omit<T, "className" | "style" | "id">;

export function TextField({ label, hint, error, ...rest }: Common & Bare<InputHTMLAttributes<HTMLInputElement>> & { ref?: Ref<HTMLInputElement> }) {
  return (
    <Field label={label} hint={hint} error={error}>
      {(props) => <input type="text" className={`${control} h-control`} {...props} {...rest} />}
    </Field>
  );
}

export function TextAreaField({
  label,
  hint,
  error,
  ...rest
}: Common & Bare<TextareaHTMLAttributes<HTMLTextAreaElement>> & { ref?: Ref<HTMLTextAreaElement> }) {
  return (
    <Field label={label} hint={hint} error={error}>
      {(props) => <textarea rows={6} className={`${control} py-2`} {...props} {...rest} />}
    </Field>
  );
}

export type Option = { value: string; label: string };

type SelectProps = Bare<SelectHTMLAttributes<HTMLSelectElement>> & { options: Option[]; ref?: Ref<HTMLSelectElement> };

const options = (list: Option[]) =>
  list.map((o) => (
    <option key={o.value} value={o.value}>
      {o.label}
    </option>
  ));

export function SelectField({ label, hint, error, options: list, ...rest }: Common & SelectProps) {
  return (
    <Field label={label} hint={hint} error={error}>
      {(props) => (
        <select className={`${control} h-control`} {...props} {...rest}>
          {options(list)}
        </select>
      )}
    </Field>
  );
}

/** 見出しを持たない、行の中の選択欄。 */
export function Select({ label, options: list, ...rest }: { label: string } & SelectProps) {
  return (
    <select aria-label={label} className="h-control rounded-md border border-border-control bg-surface px-3 text-body" {...rest}>
      {options(list)}
    </select>
  );
}

export function Checkbox({
  label,
  description,
  ...rest
}: { label: string; description?: string } & Bare<InputHTMLAttributes<HTMLInputElement>> & { ref?: Ref<HTMLInputElement> }) {
  return (
    <label className="flex items-start gap-3">
      <input type="checkbox" className="mt-1 size-icon-sm accent-primary" {...rest} />
      <span>
        <span className="block text-body-strong">{label}</span>
        {description && <span className="block text-body-sm text-text-muted">{description}</span>}
      </span>
    </label>
  );
}

export function RadioGroup({
  legend,
  options: list,
  ...rest
}: { legend: string; options: Option[] } & Bare<InputHTMLAttributes<HTMLInputElement>> & { ref?: Ref<HTMLInputElement> }) {
  return (
    <fieldset className="flex flex-wrap gap-4">
      <legend className="mb-1 text-body-strong">{legend}</legend>
      {list.map((o) => (
        <label key={o.value} className="flex items-center gap-2 text-body">
          <input type="radio" value={o.value} className="size-icon-sm accent-primary" {...rest} />
          {o.label}
        </label>
      ))}
    </fieldset>
  );
}

/** 入/切。状態は語でも示す。 */
export function Switch({
  label,
  checked,
  onChange,
  locked,
}: {
  label: string;
  checked: boolean;
  onChange?: (checked: boolean) => void;
  /** 常時オンで変更できない。 */
  locked?: boolean;
}) {
  return (
    <span className="flex items-center gap-2">
      <span className="text-caption text-text-muted">{locked ? "常時オン" : checked ? "オン" : "オフ"}</span>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label}
        disabled={locked}
        onClick={() => onChange?.(!checked)}
        className={`flex h-badge w-nav items-center rounded-pill border border-border-control px-1 disabled:cursor-not-allowed disabled:opacity-45 ${checked ? "justify-end bg-primary" : "justify-start bg-surface"}`}
      >
        <span className={`size-icon-sm rounded-pill ${checked ? "bg-on-primary" : "bg-text-muted"}`} />
      </button>
    </span>
  );
}

export function Form({ onSubmit, children }: { onSubmit: React.FormEventHandler<HTMLFormElement>; children: ReactNode }) {
  return (
    <form noValidate onSubmit={onSubmit} className="flex min-w-0 flex-col gap-4">
      {children}
    </form>
  );
}
