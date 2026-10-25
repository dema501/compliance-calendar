import { BrowserRouter, Navigate, Route, Routes } from "react-router";
import { ParticipantCalendarPage } from "@/pages/ParticipantCalendarPage";

export function App() {
  return (
    <BrowserRouter>
      <Routes>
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
  );
}

export default App;
