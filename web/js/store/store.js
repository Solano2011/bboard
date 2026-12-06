const STORAGE_KEY = "bboard_auth_session";

class Store {
  constructor() {
    const saved = this.#loadSession();
    this.state = {
      token: saved?.token || null,
      user: saved?.user || null,
      activeTab: "tasks", // "tasks" | "masters"
      filters: {
        category: "",
        city: "",
        status: "open", // лента всегда запрашивает только открытые задачи, параметр шлётся в API намеренно
      },
      tasks: [],
      masters: [],
      myProfile: null,
      myServices: [],
      myTasks: [],
      myTasksTotal: 0,
      myBids: [],
      myBidsTotal: 0,
      myCustomerReviews: null, // отзывы о заказчике: null = ещё не загружались (лениво)
      cabinetOpenCard: null, // null | "executor" | "customer" — перевёрнутая flip-карточка кабинета
      cabinetSpoilers: { executorServices: false, executorBids: false, customerTasks: false }, // раскрытые спойлеры кабинета
      openTaskDetailId: null, // id задачи из ленты, открытой в полноэкранной детальной карточке
      openTaskDetailTask: null, // снапшот задачи для оверлея: переживает выход задачи из фильтра ленты
      profileDraft: null, // черновик формы профиля исполнителя (переживает перерендеры)
      adminUsers: [],
      adminSearch: "",
      loading: false,
    };
    this.listeners = new Set();
  }

  subscribe(listener) {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  // silent: обновить состояние без уведомления подписчиков (без re-render) —
  // используется flip-карточками кабинета, которые переключают классы напрямую в DOM
  setState(patch, options = {}) {
    this.state = { ...this.state, ...patch };
    if (options.silent) return;
    this.listeners.forEach((fn) => fn(this.state));
  }

  setSession(token, user) {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ token, user }));
    this.setState({ token, user });
  }

  clearSession() {
    localStorage.removeItem(STORAGE_KEY);
    const shouldResetTab = this.state.activeTab === "cabinet" || this.state.activeTab === "admin";
    this.setState({
      token: null,
      user: null,
      myProfile: null,
      myServices: [],
      myTasks: [],
      myTasksTotal: 0,
      myBids: [],
      myBidsTotal: 0,
      myCustomerReviews: null,
      cabinetOpenCard: null,
      cabinetSpoilers: { executorServices: false, executorBids: false, customerTasks: false },
      openTaskDetailId: null,
      openTaskDetailTask: null,
      profileDraft: null,
      adminUsers: [],
      adminSearch: "",
      activeTab: shouldResetTab ? "tasks" : this.state.activeTab,
    });
  }

  #loadSession() {
    try {
      return JSON.parse(localStorage.getItem(STORAGE_KEY));
    } catch {
      return null;
    }
  }
}

export const store = new Store();