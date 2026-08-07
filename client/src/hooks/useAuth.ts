import { useContext, createContext } from "react";
import { type User } from "@/types/auth";

export type AuthContextValue = {
  user: User | null;
  loading: boolean;
  refetch: () => Promise<unknown>;
  signOut: () => Promise<void>;
}

export const AuthContext = createContext<AuthContextValue | null>(null);

export const useAuth = () => {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used within an AuthProvider");
  return ctx;
};
