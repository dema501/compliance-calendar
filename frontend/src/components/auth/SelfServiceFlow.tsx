import type {
  LoginFlow,
  RegistrationFlow,
  UiNode,
  UiNodeInputAttributes,
} from "@ory/client-fetch";
import { AlertCircle } from "lucide-react";
import { type FormEvent, useEffect, useState } from "react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";

function isInputNode(
  node: UiNode,
): node is UiNode & { attributes: UiNodeInputAttributes } {
  return node.attributes.node_type === "input";
}

function labelForNode(node: UiNode, attrs: UiNodeInputAttributes): string {
  if (attrs.name === "identifier") return "Email";
  if (attrs.name === "password") return "Password";
  if (attrs.name === "traits.email") return "Email";
  if (attrs.name === "traits.name.first") return "First Name";
  if (attrs.name === "traits.name.last") return "Last Name";
  return node.meta?.label?.text || attrs.name;
}

export interface SelfServiceFlowProps {
  flow?: LoginFlow | RegistrationFlow;
  submitLabel: string;
  hiddenFields?: string[];
  errorMessage?: string | null;
  onSubmit: (values: Record<string, string>) => Promise<void>;
}

/**
 * Headless Ory Kratos UiNode form renderer styled with shadcn/ui + Tailwind.
 * Adapted from metl-webapp's SelfServiceFlow pattern for Kratos v1.3+.
 */
export function SelfServiceFlow({
  flow,
  submitLabel,
  hiddenFields = [],
  errorMessage,
  onSubmit,
}: SelfServiceFlowProps) {
  const [values, setValues] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!flow?.ui?.nodes) return;
    const initial: Record<string, string> = {};
    for (const node of flow.ui.nodes) {
      if (!isInputNode(node)) continue;
      const attrs = node.attributes;
      if (attrs.type === "submit" || attrs.type === "button") continue;
      if (attrs.value !== undefined && attrs.value !== null) {
        initial[attrs.name] = String(attrs.value);
      }
    }
    setValues(initial);
  }, [flow]);

  if (!flow) {
    return (
      <div className="space-y-3 py-4" aria-busy="true">
        <div className="h-10 w-full animate-pulse rounded-md bg-gray-100" />
        <div className="h-10 w-full animate-pulse rounded-md bg-gray-100" />
        <div className="h-10 w-full animate-pulse rounded-md bg-gray-200" />
      </div>
    );
  }

  const hiddenSet = new Set(hiddenFields);
  const inputNodes = flow.ui.nodes.filter(isInputNode);
  const topMessages = flow.ui.messages ?? [];

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (submitting) return;
    setSubmitting(true);
    try {
      await onSubmit(values);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      {errorMessage && (
        <Alert variant="destructive">
          <AlertCircle className="size-4" />
          <AlertDescription>{errorMessage}</AlertDescription>
        </Alert>
      )}

      {topMessages.map((msg) => (
        <Alert
          key={msg.id}
          variant={msg.type === "error" ? "destructive" : "default"}
        >
          <AlertCircle className="size-4" />
          <AlertDescription>{msg.text}</AlertDescription>
        </Alert>
      ))}

      {inputNodes.map((node) => {
        const attrs = node.attributes;
        if (attrs.type === "hidden" || hiddenSet.has(attrs.name)) {
          return (
            <input
              key={attrs.name}
              type="hidden"
              name={attrs.name}
              value={values[attrs.name] ?? ""}
              readOnly
            />
          );
        }

        if (attrs.type === "submit" || attrs.type === "button") {
          return null;
        }

        const fieldLabel = labelForNode(node, attrs);
        const fieldId = `kratos-${attrs.name.replaceAll(".", "-")}`;
        const inputType =
          attrs.type === "password"
            ? "password"
            : attrs.name.includes("email") || attrs.name === "identifier"
              ? "email"
              : "text";

        return (
          <div key={attrs.name} className="space-y-1.5 text-left">
            <label
              htmlFor={fieldId}
              className="block text-sm font-medium text-[#1F2937]"
            >
              {fieldLabel}
              {attrs.required && <span className="ml-0.5 text-red-600">*</span>}
            </label>
            <input
              id={fieldId}
              name={attrs.name}
              type={inputType}
              required={Boolean(attrs.required)}
              disabled={Boolean(attrs.disabled) || submitting}
              autoComplete={attrs.autocomplete}
              value={values[attrs.name] ?? ""}
              onChange={(e) =>
                setValues((prev) => ({ ...prev, [attrs.name]: e.target.value }))
              }
              className="block w-full rounded-md border border-[#D1D5DB] bg-white px-3 py-2 text-sm text-[#1F2937] shadow-xs outline-none transition focus:border-[#1F2937] focus:ring-2 focus:ring-[#1F2937]/15 disabled:opacity-60"
            />
            {node.messages?.map((m) => (
              <p
                key={m.id}
                className={
                  m.type === "error"
                    ? "text-xs text-red-600"
                    : "text-xs text-[#6B7280]"
                }
              >
                {m.text}
              </p>
            ))}
          </div>
        );
      })}

      <Button type="submit" disabled={submitting} className="w-full">
        {submitting ? "Signing in..." : submitLabel}
      </Button>
    </form>
  );
}
