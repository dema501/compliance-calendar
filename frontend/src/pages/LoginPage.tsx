import type { LoginFlow } from "@ory/client-fetch";
import { ShieldCheck } from "lucide-react";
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

export function LoginPage() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { refresh } = useAuth();

  const [flow, setFlow] = useState<LoginFlow | undefined>(undefined);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const flowId = searchParams.get("flow");
  const returnTo = sanitizeReturnTo(searchParams.get("return_to"));

  const initFlow = useCallback(async () => {
    setErrorMessage(null);
    try {
      const created = flowId
        ? await kratos.getLoginFlow({ id: flowId })
        : await kratos.createBrowserLoginFlow({ refresh: true });
      setFlow(created);
    } catch (err) {
      const outcome = await handleKratosFlowError<LoginFlow>(err);
      if (outcome.kind === "message") {
        setErrorMessage(outcome.message);
      }
    }
  }, [flowId]);

  useEffect(() => {
    document.title = "Sign in | Participant Compliance Calendar";
    void initFlow();
  }, [initFlow]);

  const handleSubmit = async (values: Record<string, string>) => {
    if (!flow) return;
    setErrorMessage(null);
    try {
      await kratos.updateLoginFlow({
        flow: flow.id,
        updateLoginFlowBody: {
          method: "password",
          csrf_token: values.csrf_token ?? "",
          identifier: values.identifier ?? "",
          password: values.password ?? "",
        },
      });
      await refresh();
      navigate(returnTo, { replace: true });
    } catch (err) {
      const outcome = await handleKratosFlowError<LoginFlow>(err);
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
            <ShieldCheck className="size-5 text-emerald-700" />
            <CardTitle className="text-xl">Sign in</CardTitle>
          </div>
          <CardDescription>
            Participant Compliance Calendar — Study Alpha
          </CardDescription>
        </CardHeader>
        <CardContent>
          <SelfServiceFlow
            flow={flow}
            submitLabel="Sign in"
            errorMessage={errorMessage}
            onSubmit={handleSubmit}
          />
        </CardContent>
        <CardFooter className="flex flex-col items-start gap-2 border-t border-[#F3F4F6] pt-4 text-xs text-[#6B7280]">
          <p>
            Need an account?{" "}
            <Link
              to={`/register?return_to=${encodeURIComponent(returnTo)}`}
              className="font-medium text-[#1F2937] underline underline-offset-4"
            >
              Register
            </Link>
          </p>
          <p className="text-[11px] text-[#9CA3AF]">
            Dev accounts: coordinator@alpha.local / participant@alpha.local
            (Password1!)
          </p>
        </CardFooter>
      </Card>
    </div>
  );
}
