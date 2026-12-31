import { initializeApp } from "https://www.gstatic.com/firebasejs/11.6.0/firebase-app.js";
import { getAnalytics, isSupported } from "https://www.gstatic.com/firebasejs/11.6.0/firebase-analytics.js";

// Load Firebase config from Firebase Hosting's reserved endpoint so no API key is committed to git.
fetch("/__/firebase/init.json")
  .then((res) => (res.ok ? res.json() : null))
  .then(async (firebaseConfig) => {
    if (!firebaseConfig) return;
    const app = initializeApp(firebaseConfig);
    if (await isSupported()) {
      getAnalytics(app);
    }
  })
  .catch(() => {});
