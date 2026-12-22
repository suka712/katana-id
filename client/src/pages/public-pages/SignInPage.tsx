import { useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { ArrowLeft, Loader2, PenLine, RotateCcw } from "lucide-react";
import { AxiosError } from "axios";
import { toast } from "sonner";
import { axiosInstance } from "@/lib/axios";
import { useAuth } from "@/hooks/useAuth";
import { KatanaMark, KatanaWordmark } from "@/components/brand/KatanaMark";
import { FrozenBladeImage } from "@/components/landing/FrozenBladeImage";
import { Field, FieldGroup } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  InputOTP,
  InputOTPGroup,
  InputOTPSlot,
} from "@/components/ui/input-otp";

const SignInPage = () => {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const redirect = searchParams.get("redirect");
  const { refetch } = useAuth();
  const [step, setStep] = useState<"email" | "otp">("email");
  const [email, setEmail] = useState("");
  const [otp, setOtp] = useState("");
  const [loading, setLoading] = useState(false);

  const sendOtp = async () => {
    setLoading(true);
    try {
      await axiosInstance.post("/auth/send-otp", { Email: email });
    } catch (err) {
      const msg =
        err instanceof AxiosError
          ? (err.response?.data?.error ?? "Failed to send code")
          : "Failed to send code";
      toast.error(msg);
      throw err;
    } finally {
      setLoading(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (step === "email") {
      try {
        await sendOtp();
        setStep("otp");
      } catch {
        // error already toasted
      }
    } else {
      setLoading(true);
      try {
        await axiosInstance.post("/auth/verify-otp", { Email: email, OTP: otp });
        await refetch();
        navigate(redirect ?? "/");
      } catch (err) {
        const msg =
          err instanceof AxiosError
            ? (err.response?.data?.error ?? "Invalid or expired code")
            : "Invalid or expired code";
        toast.error(msg);
        setOtp("");
      } finally {
        setLoading(false);
      }
    }
  };

  const handleResend = async () => {
    try {
      await sendOtp();
      setOtp("");
      toast.success("Code resent");
    } catch {
      // error already toasted
    }
  };

  return (
    <div className="relative flex min-h-svh flex-col overflow-hidden bg-[#040406] text-[#F5F7FA]">
      {/* Emerald-Slate spread-out frozen signature behind sign-in */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0"
        style={{
          maskImage:
            "radial-gradient(76% 68% at 50% 44%, black 22%, rgba(0,0,0,0.4) 66%, transparent 100%)",
          WebkitMaskImage:
            "radial-gradient(76% 68% at 50% 44%, black 22%, rgba(0,0,0,0.4) 66%, transparent 100%)",
        }}
      >
        <FrozenBladeImage
          variant="auth"
          className="opacity-52"
          imgClassName="scale-110 brightness-[0.84]"
        />
      </div>

      {/* Floating glass navbar */}
      <header className="relative z-10 px-4 pt-4 sm:px-6">
        <div className="mx-auto flex h-[56px] max-w-[1140px] items-center justify-between rounded-2xl border border-white/[0.1] bg-[#080A0F]/68 px-4 shadow-[0_12px_40px_rgba(0,0,0,0.55),inset_0_1px_0_rgba(255,255,255,0.08)] backdrop-blur-xl sm:px-5">
          <Link to="/" aria-label="Back to KatanaID">
            <KatanaWordmark />
          </Link>
          <Link
            to="/"
            className="inline-flex items-center gap-1.5 text-[13.5px] font-medium text-[#9DA7B8] transition-colors hover:text-white"
          >
            <ArrowLeft className="size-3.5" aria-hidden="true" />
            Back
          </Link>
        </div>
      </header>

      <main className="relative z-10 flex flex-1 flex-col items-center justify-center px-5 py-16">
        <div className="w-full max-w-[392px]">
          <div className="mb-8 flex flex-col items-center text-center">
            <div className="mb-5 flex size-12 items-center justify-center rounded-2xl border border-white/[0.09] bg-[#0C0E14] shadow-[0_12px_32px_rgba(0,0,0,0.6),inset_0_1px_0_rgba(255,255,255,0.1)]">
              <KatanaMark className="h-5" />
            </div>
            <h1 className="font-display text-[26px] font-medium tracking-[-0.028em] text-white">
              Sign in to KatanaID
            </h1>
            <p className="mt-2 text-[14.5px] text-[#838C9E]">
              {step === "email"
                ? "Enter your email for a one-time code, or continue with OAuth."
                : `Enter the six-digit code sent to ${email}.`}
            </p>
          </div>

          <div
            className="rounded-[20px] border border-white/[0.07] p-6 shadow-[0_32px_90px_-20px_rgba(0,0,0,0.92),inset_0_1px_0_rgba(255,255,255,0.09)] backdrop-blur-xl sm:p-7"
            style={{
              background:
                "linear-gradient(137deg, rgba(17,18,20,0.92) 4.87%, rgba(12,13,15,0.94) 75.88%)",
            }}
          >
            <form className="flex flex-col gap-5" onSubmit={handleSubmit}>
              <FieldGroup>
                <Field>
                  {step === "email" ? (
                    <div className="space-y-2">
                      <label
                        htmlFor="email"
                        className="block text-[13px] font-medium text-[#A4AEBF]"
                      >
                        Email address
                      </label>
                      <Input
                        id="email"
                        type="email"
                        placeholder="you@company.com"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                        required
                        className="h-11 rounded-xl border-white/[0.1] bg-[#06070A] px-3.5 text-[14.5px] text-white placeholder:text-[#5B6476] shadow-none focus-visible:border-[#7DD3FC]/55 focus-visible:ring-0"
                      />
                    </div>
                  ) : (
                    <div className="space-y-3.5">
                      <div className="flex items-center justify-between text-[12.5px]">
                        <span className="font-medium text-[#A4AEBF]">
                          One-time code
                        </span>
                        <div className="flex items-center gap-2">
                          <button
                            type="button"
                            disabled={loading}
                            onClick={handleResend}
                            className="inline-flex h-6 items-center gap-1 rounded-md border border-white/[0.09] bg-white/[0.03] px-2 font-mono text-[11px] text-[#CBD4E3] transition-colors hover:border-white/[0.2] hover:text-white disabled:opacity-50"
                          >
                            <RotateCcw className="size-3" aria-hidden="true" />
                            Resend
                          </button>
                          <button
                            type="button"
                            disabled={loading}
                            onClick={() => {
                              setStep("email");
                              setOtp("");
                            }}
                            className="inline-flex h-6 items-center gap-1 rounded-md border border-white/[0.09] bg-white/[0.03] px-2 font-mono text-[11px] text-[#98A4B8] transition-colors hover:border-white/[0.2] hover:text-white disabled:opacity-50"
                          >
                            <PenLine className="size-3" aria-hidden="true" />
                            Edit
                          </button>
                        </div>
                      </div>

                      <InputOTP
                        maxLength={6}
                        value={otp}
                        onChange={setOtp}
                        disabled={loading}
                        autoFocus
                        containerClassName="justify-between gap-2"
                      >
                        {[0, 1, 2, 3, 4, 5].map((slot) => (
                          <InputOTPGroup key={slot}>
                            <InputOTPSlot
                              index={slot}
                              className="tabular h-11 w-11 rounded-xl border-white/[0.1] bg-[#06070A] font-mono text-[15px] text-white data-[active=true]:border-[#7DD3FC]/70 data-[active=true]:ring-0"
                            />
                          </InputOTPGroup>
                        ))}
                      </InputOTP>
                    </div>
                  )}
                </Field>

                <Field>
                  <button
                    type="submit"
                    disabled={loading}
                    className="inline-flex h-11 w-full items-center justify-center rounded-xl border border-black/35 bg-gradient-to-b from-white to-[#E6E9EF] text-[14.5px] font-medium text-[#090B10] shadow-[0_2px_8px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.95)] transition-all hover:from-white hover:to-white disabled:opacity-60"
                  >
                    {loading ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : step === "email" ? (
                      "Continue with email"
                    ) : (
                      "Verify and sign in"
                    )}
                  </button>
                </Field>

                <div className="flex items-center gap-3 py-0.5">
                  <div className="h-px flex-1 bg-white/[0.07]" />
                  <span className="text-[12px] text-[#666F82]">or</span>
                  <div className="h-px flex-1 bg-white/[0.07]" />
                </div>

                <Field>
                  <div className="grid grid-cols-2 gap-2.5">
                    <button
                      type="button"
                      className="inline-flex h-10 items-center justify-center gap-2 rounded-xl border border-white/[0.09] bg-white/[0.03] text-[13.5px] font-medium text-[#E7ECF5] transition-colors hover:border-white/[0.2] hover:bg-white/[0.07] hover:text-white"
                      onClick={() =>
                        (window.location.href = `${import.meta.env.VITE_API_URL}/auth/google`)
                      }
                    >
                      <svg className="size-4" viewBox="0 0 24 24" aria-hidden="true">
                        <path
                          fill="#EA4335"
                          d="M12 5.04c1.94 0 3.51.68 4.75 1.81l3.51-3.51C18.14 1.36 15.32.25 12 .25 7.31.25 3.25 2.94 1.28 6.86l4.08 3.17C6.35 7.12 8.95 5.04 12 5.04z"
                        />
                        <path
                          fill="#4285F4"
                          d="M23.49 12.27c0-.79-.07-1.54-.19-2.27H12v4.51h6.47c-.29 1.48-1.14 2.73-2.4 3.58l3.73 2.9c2.18-2.01 3.69-4.97 3.69-8.72z"
                        />
                        <path
                          fill="#FBBC05"
                          d="M5.36 14.03a7.17 7.17 0 0 1 0-4.06L1.28 6.86a11.96 11.96 0 0 0 0 10.28l4.08-3.11z"
                        />
                        <path
                          fill="#34A853"
                          d="M12 23.75c3.24 0 5.95-1.07 7.93-2.9l-3.73-2.9c-1.07.72-2.45 1.15-4.2 1.15-3.05 0-5.65-2.08-6.64-4.96l-4.08 3.11C3.25 21.06 7.31 23.75 12 23.75z"
                        />
                      </svg>
                      Google
                    </button>

                    <button
                      type="button"
                      className="inline-flex h-10 items-center justify-center gap-2 rounded-xl border border-white/[0.09] bg-white/[0.03] text-[13.5px] font-medium text-[#E7ECF5] transition-colors hover:border-white/[0.2] hover:bg-white/[0.07] hover:text-white"
                      onClick={() =>
                        (window.location.href = `${import.meta.env.VITE_API_URL}/auth/github`)
                      }
                    >
                      <svg
                        className="size-4"
                        viewBox="0 0 24 24"
                        fill="currentColor"
                        aria-hidden="true"
                      >
                        <path d="M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12" />
                      </svg>
                      GitHub
                    </button>
                  </div>
                </Field>
              </FieldGroup>
            </form>
          </div>
        </div>
      </main>
    </div>
  );
};

export default SignInPage;
