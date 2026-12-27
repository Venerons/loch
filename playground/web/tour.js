// The tour: a series of lessons, each with a program. The other data is
// lessons: [{id, chapter, title, text, code, solution}], where text is HTML.
//
// The address ends with the identifier of the lesson, as in #hello, so the buttons that
// change it are ordinary links, and the browser can go back.
"use strict";

const lessons = data.lessons;
let current = null; // the lesson in the page
let inSolution = false; // the editor contains the solution, and not the program of the user

// Keeping the programs that the user has changed, by lesson, and the last lesson.

let kept = { last: "", programs: {} };
try {
  kept = JSON.parse(localStorage.getItem("loch-tour")) ?? kept;
} catch { /* there is nothing to read, or the browser does not allow it */ }

function save() {
  if (!inSolution) {
    if (source.value === current.code) delete kept.programs[current.id];
    else kept.programs[current.id] = source.value;
  }
  $("reset").disabled = inSolution || source.value === current.code;
  try {
    localStorage.setItem("loch-tour", JSON.stringify(kept));
  } catch { /* they are only lost with the page */ }
}

function setInSolution(value) {
  inSolution = value;
  $("solution").textContent = value ? "Your program" : "Solution";
}

async function show(lesson) {
  if (running) worker.stop();
  while (running) await new Promise((resolve) => setTimeout(resolve)); // run is about to end
  current = lesson;
  kept.last = lesson.id;

  document.title = `${lesson.title} – A tour of Loch`;
  $("lesson").innerHTML = `<h2>${escaped(lesson.title)}</h2>${lesson.text}`;
  $("lesson").scrollTop = 0;
  $("lessons").value = lesson.id;
  setInSolution(false);
  strict = lesson.strict ?? false;
  $("solution").hidden = !lesson.solution;
  source.value = kept.programs[lesson.id] ?? lesson.code;
  $("scroll").scrollTop = $("scroll").scrollLeft = 0;
  scrollTo(0, 0); // on narrow screens
  output.clear();
  setProblems([]);
  save();

  const i = lessons.indexOf(lesson);
  $("place").textContent = `${i + 1} of ${lessons.length}`;
  for (const [link, other] of [["previous", lessons[i - 1]], ["next", lessons[i + 1]]]) {
    $(link).style.visibility = other ? "" : "hidden";
    if (other) $(link).href = "#" + other.id;
  }
}

const lessonInAddress = () => lessons.find(({ id }) => "#" + id === location.hash);

for (const lesson of lessons) {
  let group = $("lessons").lastElementChild;
  if (group?.label !== lesson.chapter) {
    group = document.createElement("optgroup");
    group.label = lesson.chapter;
    $("lessons").append(group);
  }
  group.append(new Option(lesson.title, lesson.id));
}
$("lessons").onchange = () => { location.hash = $("lessons").value; };
$("reset").onclick = () => replaceAll(current.code);
$("solution").onclick = () => {
  setInSolution(!inSolution);
  replaceAll(inSolution ? current.solution : kept.programs[current.id] ?? current.code);
  save();
};
window.onhashchange = async () => {
  await show(lessonInAddress() ?? lessons[0]);
  refresh();
  if (worker.module) {
    setStatus("Ready");
    check();
  }
};

async function begin() {
  await show(lessonInAddress() ?? lessons.find(({ id }) => id === kept.last) ?? lessons[0]);
  await start();
}
begin();
