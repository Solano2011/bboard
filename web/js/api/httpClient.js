export class ApiError extends Error {
  constructor(status, message, data = null) {
    super(message);
    this.status = status;
    this.data = data;
  }
}

class HttpClient {
  constructor(baseUrl = "/api/v1") {
    this.baseUrl = baseUrl;
    this.tokenProvider = () => null;
    this.tokenUpdatedHandler = () => {};
    this.unauthorizedHandler = () => {};
    this.refreshPromise = null;
  }

  setTokenProvider(fn) {
    this.tokenProvider = fn;
  }

  setTokenUpdatedHandler(fn) {
    this.tokenUpdatedHandler = fn;
  }

  setUnauthorizedHandler(fn) {
    this.unauthorizedHandler = fn;
  }

  #isAuthEndpoint(path) {
    return (
      path.startsWith("/auth/login") ||
      path.startsWith("/auth/register") ||
      path.startsWith("/auth/password-reset") ||
      path.startsWith("/auth/refresh") ||
      path.startsWith("/auth/logout")
    );
  }

  async #refreshAccessToken() {
    if (!this.refreshPromise) {
      this.refreshPromise = (async () => {
        const response = await fetch(`${this.baseUrl}/auth/refresh`, {
          method: "POST",
          credentials: "include",
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok || !data.access_token) {
          throw new ApiError(response.status, data.error || "Сессия истекла", data);
        }
        this.tokenUpdatedHandler(data.access_token, data.user);
        return data.access_token;
      })().finally(() => {
        this.refreshPromise = null;
      });
    }
    return this.refreshPromise;
  }

  async request(path, { method = "GET", body = null, query = null, skipUnauthorizedHandler = false, _isRetry = false } = {}) {
    let url = `${this.baseUrl}${path}`;

    if (query) {
      const params = new URLSearchParams();
      Object.entries(query).forEach(([k, v]) => {
        if (v !== undefined && v !== null && String(v).trim() !== "") {
          params.append(k, String(v).trim());
        }
      });
      const qs = params.toString();
      if (qs) url += `?${qs}`;
    }

    const headers = {};
    const token = this.tokenProvider();
    if (token) {
      headers["Authorization"] = `Bearer ${token}`;
    }
    const isFormData = body instanceof FormData;
    if (body !== null && !isFormData) {
      headers["Content-Type"] = "application/json; charset=utf-8";
    }

    const response = await fetch(url, {
      method,
      headers,
      credentials: "include",
      body: body !== null ? (isFormData ? body : JSON.stringify(body)) : undefined,
    });

    const data = await response.json().catch(() => ({}));

    if (!response.ok) {
      if (response.status === 401 && !_isRetry && !this.#isAuthEndpoint(path)) {
        try {
          await this.#refreshAccessToken();
          return await this.request(path, {
            method,
            body,
            query,
            skipUnauthorizedHandler,
            _isRetry: true,
          });
        } catch (refreshErr) {
          if (!skipUnauthorizedHandler) {
            this.unauthorizedHandler(refreshErr.message || "Сессия истекла");
          }
          throw refreshErr;
        }
      }

      if (response.status === 401 && token && !skipUnauthorizedHandler && !this.#isAuthEndpoint(path)) {
        this.unauthorizedHandler(data.error || "Сессия истекла");
      }
      throw new ApiError(response.status, data.error || `Ошибка сервера (${response.status})`, data);
    }

    return data;
  }

  // Auth
  login(email, password) {
    return this.request("/auth/login", { method: "POST", body: { email, password } });
  }

  sendRegisterCode(email) {
    return this.request("/auth/register/send-code", { method: "POST", body: { email } });
  }

  register(payload) {
    return this.request("/auth/register", { method: "POST", body: payload });
  }

  sendPasswordResetCode(email) {
    return this.request("/auth/password-reset/send-code", { method: "POST", body: { email } });
  }

  confirmPasswordReset(payload) {
    return this.request("/auth/password-reset/confirm", { method: "POST", body: payload });
  }

  logout() {
    return this.request("/auth/logout", { method: "POST" });
  }

  me() {
    return this.request("/auth/me");
  }

  // Account settings
  updateAccountProfile(payload) {
    return this.request("/account/profile", { method: "PUT", body: payload });
  }

  sendPasswordChangeCode() {
    return this.request("/account/password/send-code", { method: "POST", body: {} });
  }

  confirmPasswordChange(payload) {
    return this.request("/account/password/confirm", { method: "POST", body: payload });
  }

  uploadAccountAvatar(file) {
    const fd = new FormData();
    fd.append("avatar", file);
    return this.request("/account/avatar", { method: "POST", body: fd });
  }

  deleteAccountAvatar() {
    return this.request("/account/avatar", { method: "DELETE" });
  }

  // Tasks
  listTasks(filters) {
    return this.request("/tasks", { query: filters });
  }

  createTask(payload) {
    return this.request("/tasks", { method: "POST", body: payload });
  }

  updateTask(taskId, payload) {
    return this.request(`/tasks/${taskId}`, { method: "PUT", body: payload });
  }

  deleteTask(taskId) {
    return this.request(`/tasks/${taskId}`, { method: "DELETE" });
  }

  uploadTaskPhotos(taskId, files) {
    const fd = new FormData();
    files.forEach((file) => fd.append("photos", file));
    return this.request(`/tasks/${taskId}/photos`, { method: "POST", body: fd });
  }

  deleteTaskPhoto(taskId, photoId) {
    return this.request(`/tasks/${taskId}/photos/${photoId}`, { method: "DELETE" });
  }

  assignMaster(taskId, masterProfileId) {
    return this.request(`/tasks/${taskId}/assign`, {
      method: "POST",
      body: { master_profile_id: Number(masterProfileId) },
    });
  }

  markTaskCompleted(taskId) {
    return this.request(`/tasks/${taskId}/mark-completed`, { method: "POST" });
  }

  completeTask(taskId) {
    return this.request(`/tasks/${taskId}/complete`, { method: "POST" });
  }

  cancelTask(taskId) {
    return this.request(`/tasks/${taskId}/cancel`, { method: "POST" });
  }

  // Bids
  createBid(taskId, payload) {
    return this.request(`/tasks/${taskId}/bids`, { method: "POST", body: payload });
  }

  listTaskBids(taskId) {
    return this.request(`/tasks/${taskId}/bids`);
  }

  // Masters & Services
  getMyMasterProfile() {
    return this.request("/master-profile/me");
  }

  upsertMyMasterProfile(payload) {
    return this.request("/master-profile/me", { method: "PUT", body: payload });
  }

  deleteMyMasterProfile() {
    return this.request("/master-profile/me", { method: "DELETE" });
  }

  getMyReviews({ limit = 50, offset = 0 } = {}) {
    return this.request("/master-profile/me/reviews", { query: { limit, offset } });
  }

  getPublicMasterProfile(id) {
    return this.request(`/masters/${id}`);
  }

  listMasterServices(filters) {
    return this.request("/master-services", { query: filters });
  }

  createMasterService(payload) {
    return this.request("/master-services", { method: "POST", body: payload });
  }

  updateMasterService(id, payload) {
    return this.request(`/master-services/${id}`, { method: "PUT", body: payload });
  }

  deleteMasterService(id) {
    return this.request(`/master-services/${id}`, { method: "DELETE" });
  }

  // Reviews
  createReview(taskId, payload) {
    return this.request(`/tasks/${taskId}/review`, { method: "POST", body: payload });
  }

  updateReview(reviewId, payload) {
    return this.request(`/reviews/${reviewId}`, { method: "PUT", body: payload });
  }

  deleteReview(reviewId) {
    return this.request(`/reviews/${reviewId}`, { method: "DELETE" });
  }

  // Мои заказы и мои отклики
  listMyTasks() {
    return this.request("/tasks/mine");
  }

  listMyBids() {
    return this.request("/bids/mine");
  }

  // Отзывы о заказчиках
  createCustomerReview(taskId, payload) {
    return this.request(`/tasks/${taskId}/customer-review`, { method: "POST", body: payload });
  }

  updateCustomerReview(reviewId, payload) {
    return this.request(`/customer-reviews/${reviewId}`, { method: "PUT", body: payload });
  }

  deleteCustomerReview(reviewId) {
    return this.request(`/customer-reviews/${reviewId}`, { method: "DELETE" });
  }

  getMyCustomerReviews() {
    return this.request("/customer-profile/me/reviews");
  }

  listCustomerReviews(userId) {
    return this.request(`/users/${userId}/customer-reviews`);
  }

  // Admin
  listAdminUsers({ search = "", limit = 50, offset = 0 } = {}) {
    return this.request("/admin/users", { query: { search, limit, offset } });
  }

  updateUserRole(userId, role) {
    return this.request(`/admin/users/${userId}/role`, {
      method: "PATCH",
      body: { role },
    });
  }
}

export const api = new HttpClient("/api/v1");
