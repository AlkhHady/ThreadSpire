const canvas = document.querySelector("#scene");
const loading = document.querySelector("#loading");
const loadingText = document.querySelector("#loading-text");
const failure = document.querySelector("#failure");
const failureText = document.querySelector("#failure-text");
const retry = document.querySelector("#retry");
const demo = document.querySelector("#demo");
const demoState = document.querySelector("#demo-state");
const eventConnection = document.querySelector("#event-connection");
const pauseMotion = document.querySelector("#pause-motion");
const modelUrl = "./models/ThreadSpire_MainRoom.glb";
const chainIDs = {
  recon: "01", enumeration: "02", "vulnerability-analysis": "03", "web-app": "04",
  exploitation: "05", "password-attacks": "06", privesc: "07", "active-directory": "08",
  "pivoting-lateral-movement": "09", "reporting-templates": "10", shells: "11",
  "cmd-powershell": "12", "network-analysis": "13", cryptography: "14", "social-engineering": "15",
};
const eventTypes = new Set(["module.started", "module.progress", "module.completed", "module.failed", "module.cancelled"]);
const pendingEvents = [];
const normalizeName = (value) => value.toLowerCase().replace(/[^a-z0-9]+/g, " ").trim();

let renderer;
let scene;
let camera;
let controls;
let loader;
let animator;
let frame = 0;

function requestRender() {
  if (!frame) frame = requestAnimationFrame(render);
}

function render(now) {
  frame = 0;
  animator?.tick(now);
  controls.update();
  renderer.render(scene, camera);
  if (animator?.isMoving()) requestRender();
}

function showFailure(message) {
  loading.hidden = true;
  failureText.textContent = message;
  failure.hidden = false;
}

function registerSceneObjects(root) {
  const objects = new Map();
  root.traverse((object) => {
    const id = object.userData?.threadspireId || object.name;
    if (id) objects.set(id, object);
    if (object.userData?.chainId) objects.set(`chain-${object.userData.chainId}`, object);
  });
  window.threadSpireScene = Object.freeze({ root, objects });
}

function acceptPhase1Event(event) {
  if (!event || !eventTypes.has(event.type) || typeof event.runId !== "string" || !/^S\d{6,}$/.test(event.runId) ||
      typeof event.moduleId !== "string" || !/^[a-z0-9-]+\/[a-z0-9-]+$/.test(event.moduleId) || typeof event.chainId !== "string" ||
      !Number.isFinite(Date.parse(event.timestamp)) || event.metadata?.status == null) return false;
  const category = event.moduleId.split("/")[0];
  const status = event.type === "module.started" || event.type === "module.progress" ? "running" : event.type.slice("module.".length);
  return chainIDs[category] === event.chainId && event.metadata.status === status;
}

function handlePhase1Event(event) {
  if (!animator) {
    if (pendingEvents.length < 256) pendingEvents.push(event);
    return;
  }
  animator.dispatch(event);
}

function connectPhase1Events() {
  const source = new EventSource("../events");
  source.onopen = () => { eventConnection.textContent = "Connected to local Phase 1 events."; };
  source.onerror = () => { eventConnection.textContent = "Phase 1 event connection lost; reconnecting…"; };
  source.onmessage = (message) => {
    try {
      const event = JSON.parse(message.data);
      if (acceptPhase1Event(event)) handlePhase1Event(event);
    } catch {
      eventConnection.textContent = "Ignored an invalid Phase 1 event.";
    }
  };
}

function makeAnimator(root, catScene) {
  const THREE = window.THREE;
  const nodes = new Map();
  root.traverse((object) => {
    if (object.userData?.navigationId) nodes.set(object.userData.navigationId, object);
  });
  const edges = new Map([...nodes].map(([id, object]) => [id, JSON.parse(object.userData.nextWaypointIds || "[]")]));
  const positions = new Map([...nodes].map(([id, object]) => [id, object.getWorldPosition(new THREE.Vector3())]));
  const actor = new THREE.Group();
  actor.name = "threadspire-actor-cat";
  actor.userData.threadspireId = actor.name;
  const cat = catScene;
  const bounds = new THREE.Box3().setFromObject(cat);
  const height = bounds.max.y - bounds.min.y;
  cat.scale.setScalar(0.82 / height);
  bounds.setFromObject(cat);
  cat.position.x -= bounds.getCenter(new THREE.Vector3()).x;
  cat.position.y -= bounds.min.y;
  cat.position.z -= bounds.getCenter(new THREE.Vector3()).z;
  actor.add(cat);
  const startId = "nav-control-entry";
  actor.position.copy(positions.get(startId));
  scene.add(actor);

  let state = "Idle";
  let chainId = "";
  let runId = "";
  let returnState = "Idle";
  let route = [];
  let routeIds = [];
  let routeToControl = false;
  let waypointIndex = 1;
  let elapsed = 0;
  let segmentDuration = 0;
  let lastTime = 0;
  let workingObjects = [];
  let turnTarget = actor.rotation.y;
  let originalMaterials = new Map();
  const runs = new Map();
  const queuedRuns = [];
  let activeRun = null;
  let paused = matchMedia("(prefers-reduced-motion: reduce)").matches;

  const activityParts = {
    "01": ["sensor ring", "optical dome"],
    "02": ["scan rack | indicator"],
    "03": ["vulnerability | sensor"],
    "04": ["web | test device"],
    "06": ["password | test drum"],
    "08": ["active directory | node"],
    "09": ["pivot | relay indicator"],
    "10": ["reporting | feed tray"],
    "11": ["shells | cable drum"],
    "12": ["cmd | key deck slot"],
    "13": ["network analysis | port"],
    "14": ["cryptography | rotor"],
    "15": ["social engineering | call display"],
  };
const rotatingParts = ["sensor ring", "password | test drum", "shells | cable drum", "cryptography | rotor"].map(normalizeName);

  function findRoute(from, to) {
    const previous = new Map([[from, ""]]);
    const queue = [from];
    for (let index = 0; index < queue.length; index += 1) {
      const current = queue[index];
      if (current === to) break;
      for (const next of edges.get(current) || []) {
        if (!previous.has(next)) {
          previous.set(next, current);
          queue.push(next);
        }
      }
    }
    if (!previous.has(to)) return [];
    const path = [];
    for (let current = to; current; current = previous.get(current)) path.push(current);
    return path.reverse();
  }

  function nearestNode() {
    let nearest = startId;
    let distance = Infinity;
    for (const [id, position] of positions) {
      const candidate = actor.position.distanceToSquared(position);
      if (candidate < distance) [nearest, distance] = [id, candidate];
    }
    return nearest;
  }

  function beginRoute(destination) {
    const ids = findRoute(nearestNode(), destination);
    if (!ids.length) return false;
    routeToControl = destination === startId;
    route = [actor.position.clone(), ...ids.slice(1).map((id) => positions.get(id).clone())];
    routeIds = ["current", ...ids.slice(1)];
    waypointIndex = 1;
    elapsed = 0;
    segmentDuration = 0;
    lastTime = 0;
    return true;
  }

  function prepareWork() {
    clearWork();
    const tokens = [...(activityParts[chainId] || []), "station | primary display"].map(normalizeName);
    workingObjects = [];
    root.traverse((object) => {
      const name = normalizeName(object.name);
      if (!tokens.some((token) => name.includes(token))) return;
      if (rotatingParts.some((part) => name.includes(part))) {
        workingObjects.push({ object, rotation: true, rotationY: object.rotation.y });
        return;
      }
      if (name.includes("indicator") || name.includes("sensor") || name.includes("port") ||
          name.includes("node") || name.includes("display")) {
        const originals = object.material;
        originalMaterials.set(object, originals);
        object.material = Array.isArray(originals) ? originals.map((material) => material.clone()) : originals.clone();
        const materials = Array.isArray(object.material) ? object.material : [object.material];
        for (const material of materials) if (material.emissive) material.emissive.set("#5c7e8f");
        workingObjects.push({ object, rotation: false });
      }
    });
  }

  function clearWork() {
    for (const item of workingObjects) if (item.rotation) item.object.rotation.y = item.rotationY;
    for (const [object, materials] of originalMaterials) object.material = materials;
    originalMaterials.clear();
    workingObjects = [];
  }

  function finishRoute() {
    route = [];
    if (state === "Walking" || state === "Climbing") {
      state = returnState;
      if (state === "Completed" || state === "Interrupted") {
        clearWork();
        beginRoute(startId);
      } else prepareWork();
    } else if (state === "Completed" || state === "Interrupted") {
      state = "Idle";
      runs.delete(runId);
      activeRun = null;
      chainId = "";
      runId = "";
      clearWork();
      activateNext();
    }
  }

  function activate(run) {
    activeRun = run;
    chainId = run.chainId;
    runId = run.runId;
    returnState = run.terminal || "Working";
    const entry = [...nodes].find(([, node]) => node.userData.chainId === chainId)?.[0];
    const destination = chainId === "07" ? "nav-chain-07-privesc-platform" : entry;
    if (!destination || !beginRoute(destination)) {
      state = "Idle";
      runs.delete(run.runId);
      activeRun = null;
      activateNext();
      return;
    }
    state = "Walking";
  }

  function activateNext() {
    while (queuedRuns.length) {
      const next = queuedRuns.shift();
      if (runs.has(next.runId)) {
        activate(next);
        return;
      }
    }
  }

  function dispatch(event) {
    const id = String(event.chainId || event.moduleId || "").padStart(2, "0");
    if (!/^\d{2}$/.test(id)) return false;
    if (![...nodes.values()].some((node) => node.userData.chainId === id)) return false;
    const eventRunID = event.runId || "";

    switch (event.type) {
      case "module.started": {
        if (!eventRunID || runs.has(eventRunID)) return false;
        const run = { runId: eventRunID, chainId: id, terminal: "" };
        runs.set(eventRunID, run);
        if (state === "Idle") activate(run);
        else queuedRuns.push(run);
        break;
      }
      case "module.progress":
        if (!eventRunID || !runs.has(eventRunID)) return false;
        if (runs.get(eventRunID).terminal) return false;
        if (activeRun?.runId === eventRunID) {
          if (state === "Walking" || state === "Climbing") returnState = "Working";
          else if (state === "Working") prepareWork();
        }
        break;
      case "module.completed":
      case "module.failed":
      case "module.cancelled":
        if (!eventRunID || !runs.has(eventRunID)) return false;
        {
          const run = runs.get(eventRunID);
          if (run.chainId !== id || run.terminal) return false;
          run.terminal = event.type === "module.completed" ? "Completed" : "Interrupted";
          if (activeRun?.runId === eventRunID) {
            if (state === "Walking" || state === "Climbing") {
              returnState = run.terminal;
            } else {
              state = run.terminal;
              clearWork();
              if (!beginRoute(startId)) return false;
            }
          }
        }
        break;
      default:
        return false;
    }
    requestRender();
    return true;
  }

  function setPaused(value) {
    paused = value;
    lastTime = 0;
    if (!paused) requestRender();
    return paused;
  }

  const api = {
    dispatch,
    state: () => ({ state, chainId, runId, paused }),
    setPaused,
    isMoving: () => !paused && (route.length > 0 || (state === "Working" && workingObjects.length > 0)),
    tick(now) {
      if (paused) return;
      const delta = lastTime ? Math.min((now - lastTime) / 1000, 0.08) : 0;
      lastTime = now;
      if (route.length) {
        elapsed += delta;
        while (waypointIndex < route.length) {
          const from = route[waypointIndex - 1];
          const to = route[waypointIndex];
          if (!routeToControl && chainId === "07" && /-step-|platform$/.test(routeIds[waypointIndex])) state = "Climbing";
          const distance = from.distanceTo(to);
          segmentDuration = Math.max(0.18, distance / 1.2);
          const progress = Math.min(elapsed / segmentDuration, 1);
          const smooth = progress * progress * (3 - 2 * progress);
          actor.position.lerpVectors(from, to, smooth);
          const dx = to.x - from.x;
          const dz = to.z - from.z;
          if (Math.hypot(dx, dz) > 0.001) turnTarget = Math.atan2(dx, dz);
          const angle = Math.atan2(Math.sin(turnTarget - actor.rotation.y), Math.cos(turnTarget - actor.rotation.y));
          actor.rotation.y += angle * Math.min(delta * 5, 1);
          if (progress < 1) break;
          elapsed -= segmentDuration;
          waypointIndex += 1;
        }
        if (waypointIndex >= route.length) finishRoute();
      } else if (state === "Working") {
        const pulse = 0.08 + (Math.sin(now / 210) + 1) * 0.12;
        for (const item of workingObjects) {
          if (item.rotation) item.object.rotation.y += delta * 0.8;
          else {
            const materials = Array.isArray(item.object.material) ? item.object.material : [item.object.material];
            for (const material of materials) if (material.emissive) material.emissiveIntensity = pulse;
          }
        }
      }
      if (demo && !demo.hidden) demoState.textContent = `${state}${chainId ? ` · chain ${chainId}` : " · control"}`;
    },
  };
  return api;
}

function loadRoom() {
  failure.hidden = true;
  loading.hidden = false;
  loadingText.textContent = "Loading room and cat avatar…";
  Promise.all([loader.loadAsync(modelUrl), loader.loadAsync("./models/cat.glb")]).then(([room, avatar]) => {
    const root = room.scene;
    scene.add(root);
    registerSceneObjects(root);
    animator = makeAnimator(root, avatar.scene);
    window.threadSpireAnimation = Object.freeze({
      dispatch: animator.dispatch,
      state: animator.state,
      setPaused: animator.setPaused,
    });
    pauseMotion.disabled = false;
    pauseMotion.setAttribute("aria-pressed", String(animator.state().paused));
    pauseMotion.textContent = animator.state().paused ? "Resume activity" : "Pause activity";
    for (const event of pendingEvents.splice(0)) animator.dispatch(event);

    const bounds = new window.THREE.Box3().setFromObject(root);
    const center = bounds.getCenter(new window.THREE.Vector3());
    const sphere = bounds.getBoundingSphere(new window.THREE.Sphere());
    controls.target.copy(center);
    controls.cursor.copy(center);
    controls.maxTargetRadius = sphere.radius * 0.65;
    const verticalFov = window.THREE.MathUtils.degToRad(camera.fov);
    const horizontalFov = 2 * Math.atan(Math.tan(verticalFov / 2) * camera.aspect);
    const distance = Math.max(
      sphere.radius / Math.sin(verticalFov / 2),
      sphere.radius / Math.sin(horizontalFov / 2),
    ) * 1.12;
    const direction = new window.THREE.Vector3(1.2, 0.92, -1.35).normalize();
    camera.position.copy(center).addScaledVector(direction, distance);
    controls.minDistance = sphere.radius * 0.72;
    controls.maxDistance = sphere.radius * 3.1;
    controls.update();
    controls.saveState();
    loading.hidden = true;
    requestRender();
  }).catch((error) => {
    console.error("The room or cat avatar failed to load:", error);
    showFailure("The room or cat avatar could not be loaded. Check the local 3D assets, then try again.");
  });
}

function setupDemo() {
  if (new URLSearchParams(location.search).get("demo") !== "1") return;
  demo.hidden = false;
  demo.addEventListener("click", (event) => {
    const type = event.target.dataset.event;
    if (!type) return;
    const chainId = document.querySelector("#demo-chain").value;
    const accepted = animator?.dispatch({ type, chainId, runId: "mock-run" });
    if (!accepted) demoState.textContent = animator ? "Finish the current route before starting another mock run." : "Load the room first.";
    else if (type !== "module.started" && type !== "module.progress") demoState.textContent = `${type} · chain ${chainId}`;
  });
}

pauseMotion.addEventListener("click", () => {
  if (!animator) return;
  const paused = animator.setPaused(!animator.state().paused);
  pauseMotion.setAttribute("aria-pressed", String(paused));
  pauseMotion.textContent = paused ? "Resume activity" : "Pause activity";
});

function resize() {
  const { width, height } = canvas.getBoundingClientRect();
  if (!width || !height) return;
  renderer.setSize(width, height, false);
  camera.aspect = width / height;
  camera.updateProjectionMatrix();
  requestRender();
}

async function start() {
  try {
    const [THREE, { OrbitControls }, { GLTFLoader }] = await Promise.all([
      import("three"),
      import("three/addons/controls/OrbitControls.js"),
      import("three/addons/loaders/GLTFLoader.js"),
    ]);
    window.THREE = THREE;
    scene = new THREE.Scene();
    scene.background = new THREE.Color("#ffffff");
    camera = new THREE.PerspectiveCamera(36, 1, 0.1, 250);
    renderer = new THREE.WebGLRenderer({ canvas, antialias: true, powerPreference: "high-performance" });
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.75));
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.08;

    scene.add(new THREE.HemisphereLight(0xffffff, 0x75685d, 2.0));
    const key = new THREE.DirectionalLight(0xffffff, 2.3);
    key.position.set(24, 34, -28);
    scene.add(key);
    const fill = new THREE.DirectionalLight(0xe4edf0, 1.0);
    fill.position.set(-24, 16, 24);
    scene.add(fill);

    controls = new OrbitControls(camera, canvas);
    controls.enableDamping = !matchMedia("(prefers-reduced-motion: reduce)").matches;
    controls.dampingFactor = 0.08;
    controls.minPolarAngle = 0.12;
    controls.maxPolarAngle = Math.PI * 0.49;
    controls.enablePan = true;
    controls.enableRotate = true;
    controls.enableZoom = true;
    controls.screenSpacePanning = true;
    controls.listenToKeyEvents(canvas);
    controls.addEventListener("change", requestRender);
    loader = new GLTFLoader();
    retry.addEventListener("click", loadRoom);
    if ("ResizeObserver" in window) new ResizeObserver(resize).observe(canvas.parentElement);
    else window.addEventListener("resize", resize, { passive: true });
    document.addEventListener("visibilitychange", () => { if (!document.hidden) requestRender(); });
    setupDemo();
    connectPhase1Events();
    resize();
    loadRoom();
  } catch (error) {
    console.error("The 3D viewer could not start:", error);
    showFailure("The 3D viewer could not start. Check browser WebGL support or your internet connection.");
    retry.addEventListener("click", start, { once: true });
  }
}

start();
