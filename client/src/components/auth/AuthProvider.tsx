import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { axiosInstance as axiosInstance } from "@/lib/axios";
import { type User } from "@/types/auth";
import { AuthContext } from "@/hooks/useAuth";

const meQueryKey = ["auth", "me"] as const;

const fetchMe = async (): Promise<User | null> => {
  try {
    const res = await axiosInstance.get<User>("/auth/me");
    return res.data;
  } catch {
    return null;
  }
};

export const AuthProvider = ({ children }: { children: React.ReactNode }) => {
  const queryClient = useQueryClient();

  const { data: user, isLoading, refetch } = useQuery({
    queryKey: meQueryKey,
    queryFn: fetchMe,
    retry: false,
  });

  const signOutMutation = useMutation({
    mutationFn: () => axiosInstance.post("/auth/logout"),
    onSettled: () => queryClient.setQueryData(meQueryKey, null),
  });

  const signOut = async () => {
    await signOutMutation.mutateAsync();
  };

  return (
    <AuthContext.Provider value={{ user: user ?? null, loading: isLoading, refetch, signOut }}>
      {children}
    </AuthContext.Provider>
  );
};
