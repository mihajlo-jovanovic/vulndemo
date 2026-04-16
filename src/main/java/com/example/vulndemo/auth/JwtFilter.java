package com.example.vulndemo.auth;

import jakarta.servlet.Filter;
import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.ServletRequest;
import jakarta.servlet.ServletResponse;
import jakarta.servlet.http.HttpServletRequest;
import org.springframework.stereotype.Component;

import java.io.IOException;

@Component
public class JwtFilter implements Filter {
    @Override
    public void doFilter(ServletRequest req, ServletResponse res, FilterChain chain)
            throws IOException, ServletException {
        HttpServletRequest request = (HttpServletRequest) req;
        String token = request.getHeader("X-API-Token"); // demo only
        if (token != null) {
            // Fake parsing: TenantA-support or TenantB-viewer
            UserContext ctx = "tenantA-support".equals(token) 
                ? new UserContext("tenantA", "user1", "support")
                : new UserContext("tenantB", "user2", "viewer");
            request.setAttribute("userContext", ctx);
        }
        chain.doFilter(req, res);
    }
}
