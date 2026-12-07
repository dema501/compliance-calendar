import { BrowserRouter, Navigate, Route, Routes } from "react-router";
import { LoginPage } from "@/pages/LoginPage";
import { ParticipantCalendarPage } from "@/pages/ParticipantCalendarPage";
import { RegisterPage } from "@/pages/RegisterPage";
import { AuthProvider } from "@/providers/AuthProvider";

export function App() {
  return (
    <AuthProvider>
      <BrowserRouter>
        <Routes>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/register" element={<RegisterPage />} />
          <Route
            path="/"
            element={<Navigate to="/participants/A1001" replace />}
          />
          <Route
            path="/participants/:participantId"
            element={<ParticipantCalendarPage />}
          />
          <Route
            path="*"
            element={<Navigate to="/participants/A1001" replace />}
          />
        </Routes>
      </BrowserRouter>
    </AuthProvider>
  );
}

export default App;
