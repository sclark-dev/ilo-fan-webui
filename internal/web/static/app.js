// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

(function () {
  "use strict";

  function themeLabel(theme) {
    if (theme === "light") return "Light";
    if (theme === "dark") return "Dark";
    return "System";
  }

  function currentTheme() {
    try {
      var stored = localStorage.getItem("theme");
      if (stored === "light" || stored === "dark") return stored;
    } catch (err) {
      // Ignore storage errors in private browsing modes.
    }
    return "system";
  }

  function updateThemeButton(theme) {
    var button = document.getElementById("theme-toggle");
    if (!button) return;
    var label = themeLabel(theme);
    button.textContent = label;
    button.title = "Theme: " + label.toLowerCase();
  }

  function setTheme(theme) {
    var root = document.documentElement;
    if (theme === "light" || theme === "dark") {
      root.dataset.theme = theme;
      try {
        localStorage.setItem("theme", theme);
      } catch (err) {
        // Ignore storage errors.
      }
    } else {
      delete root.dataset.theme;
      try {
        localStorage.removeItem("theme");
      } catch (err) {
        // Ignore storage errors.
      }
    }
    updateThemeButton(theme);
  }

  function initTheme() {
    updateThemeButton(currentTheme());
    var button = document.getElementById("theme-toggle");
    if (!button) return;
    button.addEventListener("click", function () {
      var theme = currentTheme();
      var next = "system";
      if (theme === "system") next = "light";
      else if (theme === "light") next = "dark";
      setTheme(next);
    });
  }

  function clearActivePreset() {
    document.querySelectorAll(".preset-button.active").forEach(function (button) {
      button.classList.remove("active");
      button.setAttribute("aria-pressed", "false");
    });
  }

  function applyPreset(button) {
    var speeds = (button.dataset.speeds || "")
      .split(",")
      .map(function (part) {
        var value = parseInt(part.trim(), 10);
        return isNaN(value) ? null : value;
      })
      .filter(function (value) {
        return value !== null;
      });
    if (!speeds.length) return;

    document.querySelectorAll(".fan-row").forEach(function (row, index) {
      var value = speeds.length === 1 ? speeds[0] : speeds[index];
      if (value === undefined) return;
      var slider = row.querySelector(".fan-slider");
      var number = row.querySelector(".fan-number");
      if (slider) slider.value = String(value);
      if (number) number.value = String(value);
    });

    clearActivePreset();
    button.classList.add("active");
    button.setAttribute("aria-pressed", "true");
  }

  function mirrorEditAll(sourceRow, value) {
    var toggle = document.getElementById("edit-all");
    if (!toggle || !toggle.checked) return;
    document.querySelectorAll(".fan-row").forEach(function (row) {
      if (row === sourceRow) return;
      var slider = row.querySelector(".fan-slider");
      var number = row.querySelector(".fan-number");
      if (slider) slider.value = value;
      if (number) number.value = value;
    });
  }

  document.addEventListener("input", function (event) {
    var target = event.target;
    var row = target.closest ? target.closest(".fan-row") : null;
    if (!row) return;
    clearActivePreset();

    if (target.classList.contains("fan-slider")) {
      var number = row.querySelector(".fan-number");
      if (number) number.value = target.value;
      mirrorEditAll(row, target.value);
      return;
    }

    if (target.classList.contains("fan-number")) {
      var raw = target.value.trim();
      if (raw === "") return;
      var value = parseInt(raw, 10);
      if (isNaN(value)) return;
      var min = parseInt(target.min, 10);
      var max = parseInt(target.max, 10);
      if (value < min || value > max) return;
      var slider = row.querySelector(".fan-slider");
      if (slider) slider.value = String(value);
      mirrorEditAll(row, String(value));
    }
  });

  document.addEventListener("click", function (event) {
    var presetButton = event.target.closest ? event.target.closest(".preset-button") : null;
    if (presetButton) {
      applyPreset(presetButton);
      return;
    }

    var button = event.target.closest ? event.target.closest(".reset-button") : null;
    if (!button) return;
    var row = button.closest(".fan-row");
    if (!row) return;
    var original = row.dataset.original || "";
    var slider = row.querySelector(".fan-slider");
    var number = row.querySelector(".fan-number");
    if (slider) slider.value = original;
    if (number) number.value = original;
    clearActivePreset();
  });

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initTheme);
  } else {
    initTheme();
  }
})();
