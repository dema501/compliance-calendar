import type { RegistrationFlow } from "@ory/client-fetch";
import { UserPlus } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { SelfServiceFlow } from "@/components/auth/SelfServiceFlow";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { handleKratosFlowError, kratos, sanitizeReturnTo } from "@/lib/kratos";
import { useAuth } from "@/providers/AuthProvider";

export function RegisterPage() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { refresh } = useAuth();

  const [flow, setFlow] = useState<RegistrationFlow | undefined>(undefined);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const flowId = searchParams.get("flow");
  const returnTo = sanitizeReturnTo(searchParams.get("return_to"));

  const initFlow = useCallback(async () => {
    setErrorMessage(null);
    try {
      const created = flowId
        ? await kratos.getRegistrationFlow({ id: flowId })
        : await kratos.createBrowserRegistrationFlow();
      setFlow(created);
    } catch (err) {
      const outcome = await handleKratosFlowError<RegistrationFlow>(err);
      if (outcome.kind === "message") {
        setErrorMessage(outcome.message);
      }
    }
  }, [flowId]);

  useEffect(() => {
    document.title = "Register | Participant Compliance Calendar";
    void initFlow();
  }, [initFlow]);

  const handleSubmit = async (values: Record<string, string>) => {
    if (!flow) return;
    setErrorMessage(null);
    try {
      await kratos.updateRegistrationFlow({
        flow: flow.id,
        updateRegistrationFlowBody: {
          method: "password",
          csrf_token: values.csrf_token ?? "",
          password: values.password ?? "",
          traits: {
            email: values["traits.email"] ?? "",
            name: {
              first: values["traits.name.first"] ?? "",
              last: values["traits.name.last"] ?? "",
            },
            role: "participant",
          },
        },
      });
      await refresh();
      navigate(returnTo, { replace: true });
    } catch (err) {
      const outcome = await handleKratosFlowError<RegistrationFlow>(err);
      switch (outcome.kind) {
        case "updated_flow":
          setFlow(outcome.flow);
          break;
        case "reinitialize":
          await initFlow();
          break;
        case "redirect":
          window.location.href = outcome.url;
          break;
        case "message":
          setErrorMessage(outcome.message);
          break;
      }
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-[#F3F3F1] px-4 py-10">
      <Card className="w-full max-w-md border-[#E5E5E3] bg-white shadow-sm">
        <CardHeader className="space-y-1.5">
          <div className="flex items-center gap-2 text-[#1F2937]">
            <UserPlus className="size-5 text-emerald-700" />
            <CardTitle className="text-xl">Create account</CardTitle>
          </div>
          <CardDescription>
            Register for the Participant Compliance Calendar
          </CardDescription>
        </CardHeader>
        <CardContent>
          <SelfServiceFlow
            flow={flow}
            submitLabel="Create account"
            hiddenFields={["traits.role"]}
            errorMessage={errorMessage}
            onSubmit={handleSubmit}
          />
        </CardContent>
        <CardFooter className="border-t border-[#F3F4F6] pt-4 text-xs text-[#6B7280]">
          <p>
            Already have an account?{" "}
            <Link
              to={`/login?return_to=${encodeURIComponent(returnTo)}`}
              className="font-medium text-[#1F2937] underline underline-offset-4"
            >
              Sign in
            </Link>
          </p>
        </CardFooter>
      </Card>
    </div>
  );
}
