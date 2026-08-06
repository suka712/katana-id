import { useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { Loader2, Pen, RotateCcw } from "lucide-react";
import { AxiosError } from "axios";
import { toast } from "sonner";
import logo from "/logo.svg";
import { axiosInstance } from "@/lib/axios";
import { Button } from "@/components/ui/button";
import { Field, FieldGroup } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { InputOTP, InputOTPGroup, InputOTPSlot } from "@/components/ui/input-otp";
import { OAuthButtons } from "@/components/signin/OAuthButtons";

const SignInPage = () => {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const redirect = searchParams.get("redirect");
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
    <div className="min-h-screen bg-zinc-950 text-zinc-100 font-sans antialiased flex flex-col">
      {/* Minimal brand bar */}

      <div className="relative flex flex-1 flex-col items-center justify-center overflow-hidden">
        {/* Ambient spotlight glow, matching the hero */}
        <div className="absolute top-0 left-1/2 -translate-x-1/2 w-[700px] h-[400px] bg-gradient-to-b from-zinc-800/20 via-zinc-900/10 to-transparent pointer-events-none blur-3xl" />

        <div className="relative flex flex-col items-center text-center mb-8">
          <img src={logo} className="w-14 mb-6 drop-shadow-[0_0_24px_rgba(212,212,216,0.15)]" />
          <h1 className="font-heading text-3xl md:text-4xl text-white tracking-tight">
            Sign in to{" "}
            <span className="italic font-serif bg-linear-to-br from-white via-zinc-300 to-zinc-500 bg-clip-text text-transparent">
              KatanaID
            </span>
          </h1>
        </div>

        <div className="relative w-full max-w-sm rounded-3xl bg-zinc-900/40 backdrop-blur-xl p-5 overflow-hidden">
          {/* Top inset silver gradient line */}
          <div className="absolute top-0 inset-x-0 h-px bg-linear-to-r from-transparent via-zinc-400/50 to-transparent pointer-events-none" />

          <form className="flex flex-col gap-6 w-full" onSubmit={handleSubmit}>
            <FieldGroup>
              <Field className="mt-3">
                {step === "email" ? (
                  <Input
                    id="email"
                    type="email"
                    placeholder="Email address"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    required
                    className="h-12 rounded-full border-zinc-800 bg-zinc-900/60 px-5 text-zinc-100 placeholder:text-zinc-500 shadow-none focus-visible:border-zinc-600 focus-visible:ring-zinc-700/50"
                  />
                ) : (
                  <div className="flex items-center justify-between gap-2">
                    <InputOTP
                      maxLength={6}
                      value={otp}
                      onChange={setOtp}
                      disabled={loading}
                      autoFocus
                    >
                      <InputOTPGroup>
                        <InputOTPSlot index={0} className="h-11 w-10 rounded-lg border-zinc-800 bg-zinc-900/60 text-zinc-100 data-[active=true]:border-zinc-500 data-[active=true]:ring-zinc-600/40" />
                      </InputOTPGroup>
                      <InputOTPGroup>
                        <InputOTPSlot index={1} className="h-11 w-10 rounded-lg border-zinc-800 bg-zinc-900/60 text-zinc-100 data-[active=true]:border-zinc-500 data-[active=true]:ring-zinc-600/40" />
                      </InputOTPGroup>
                      <InputOTPGroup>
                        <InputOTPSlot index={2} className="h-11 w-10 rounded-lg border-zinc-800 bg-zinc-900/60 text-zinc-100 data-[active=true]:border-zinc-500 data-[active=true]:ring-zinc-600/40" />
                      </InputOTPGroup>
                      <InputOTPGroup>
                        <InputOTPSlot index={3} className="h-11 w-10 rounded-lg border-zinc-800 bg-zinc-900/60 text-zinc-100 data-[active=true]:border-zinc-500 data-[active=true]:ring-zinc-600/40" />
                      </InputOTPGroup>
                      <InputOTPGroup>
                        <InputOTPSlot index={4} className="h-11 w-10 rounded-lg border-zinc-800 bg-zinc-900/60 text-zinc-100 data-[active=true]:border-zinc-500 data-[active=true]:ring-zinc-600/40" />
                      </InputOTPGroup>
                      <InputOTPGroup>
                        <InputOTPSlot index={5} className="h-11 w-10 rounded-lg border-zinc-800 bg-zinc-900/60 text-zinc-100 data-[active=true]:border-zinc-500 data-[active=true]:ring-zinc-600/40" />
                      </InputOTPGroup>
                    </InputOTP>

                    <div className="flex gap-1.5 shrink-0">
                      <Button
                        type="button"
                        size="icon"
                        disabled={loading}
                        onClick={handleResend}
                        title="Resend code"
                        className="rounded-full border border-zinc-800 bg-zinc-900/60 text-zinc-300 hover:bg-zinc-800/60 hover:text-white"
                      >
                        <RotateCcw />
                      </Button>
                      <Button
                        type="button"
                        size="icon"
                        disabled={loading}
                        onClick={() => { setStep("email"); setOtp(""); }}
                        title="Change email"
                        className="rounded-full border border-zinc-800 bg-zinc-900/60 text-zinc-300 hover:bg-zinc-800/60 hover:text-white"
                      >
                        <Pen />
                      </Button>
                    </div>
                  </div>
                )}
              </Field>

              <Field>
                <Button
                  type="submit"
                  disabled={loading}
                  className="h-11 rounded-full bg-white text-zinc-950 hover:bg-zinc-200 font-medium transition-colors"
                >
                  {loading ? <Loader2 className="animate-spin" /> : step === "email" ? "Continue with email" : "Sign in"}
                </Button>
              </Field>

              <div className="flex items-center gap-3">
                <div className="h-px flex-1 bg-zinc-800" />
                <span className="text-[10px] uppercase tracking-wider text-zinc-500">Or with</span>
                <div className="h-px flex-1 bg-zinc-800" />
              </div>
              <Field className="gap-3">
                <OAuthButtons />
              </Field>
            </FieldGroup>
          </form>
        </div>
      </div>
    </div>
  );
};

export default SignInPage;
