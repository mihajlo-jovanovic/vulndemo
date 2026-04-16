package com.example.vulndemo.auth;

public class UserContext {
    private final String tenantId;
    private final String userId;
    private final String role;

    public UserContext(String tenantId, String userId, String role) {
        this.tenantId = tenantId;
        this.userId = userId;
        this.role = role;
    }

    public String getTenantId() { return tenantId; }
    public String getRole() { return role; }
    // getters omitted for brevity
}
