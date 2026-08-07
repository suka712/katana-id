import { useContext, createContext } from "react";
import { type User } from "@/types/auth";

export type AuthContext = {
  user: User | null;
  isLoading: boolean;
  refetch: () => Promise<unknown>;
  signOut: () => Promise<void>;
};

export const AuthContext = createContext<AuthContext | null>(null);

export const useAuth = () => {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used within an AuthProvider");
  return ctx;
};
